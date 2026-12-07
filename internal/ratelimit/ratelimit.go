package ratelimit

import (
	"container/list"
	"net/netip"
	"sync"
	"time"
)

const DefaultMaxKeys = 50000

type entry struct {
	key  string
	hits []time.Time
}

type Limiter struct {
	mu      sync.Mutex
	n       int
	window  time.Duration
	maxKeys int
	keys    map[string]*list.Element
	order   *list.List
	now     func() time.Time
}

func New(n int, window time.Duration) *Limiter {
	return &Limiter{n: n, window: window, maxKeys: DefaultMaxKeys, keys: map[string]*list.Element{}, order: list.New(), now: time.Now}
}

func ClientKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

func entryOf(el *list.Element) *entry {
	return el.Value.(*entry) //nolint:forcetypeassert // only *entry is stored
}

func (l *Limiter) sweep(now time.Time) {
	for el := l.order.Front(); el != nil; el = l.order.Front() {
		e := entryOf(el)
		if now.Sub(e.hits[len(e.hits)-1]) < l.window {
			return
		}
		l.remove(el)
	}
}

func (l *Limiter) remove(el *list.Element) {
	delete(l.keys, entryOf(el).key)
	l.order.Remove(el)
}

func (l *Limiter) live(key string, now time.Time) (*list.Element, int) {
	el, ok := l.keys[key]
	if !ok {
		return nil, 0
	}
	e := entryOf(el)
	i := 0
	for i < len(e.hits) && now.Sub(e.hits[i]) >= l.window {
		i++
	}
	if i == len(e.hits) {
		l.remove(el)
		return nil, 0
	}
	e.hits = e.hits[i:]
	return el, len(e.hits)
}

func (l *Limiter) hit(el *list.Element, key string, now time.Time) {
	if el == nil {
		for l.order.Len() >= max(l.maxKeys, 1) {
			l.remove(l.order.Front())
		}
		l.keys[key] = l.order.PushBack(&entry{key: key, hits: []time.Time{now}})
		return
	}
	e := entryOf(el)
	if keep := max(l.n, 1) - 1; len(e.hits) > keep {
		e.hits = append(e.hits[:0], e.hits[len(e.hits)-keep:]...)
	}
	e.hits = append(e.hits, now)
	l.order.MoveToBack(el)
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	el, n := l.live(key, now)
	if n >= l.n {
		return false
	}
	l.hit(el, key, now)
	return true
}

func (l *Limiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	_, n := l.live(key, now)
	return n >= l.n
}

func (l *Limiter) Record(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	el, _ := l.live(key, now)
	l.hit(el, key, now)
}

func (l *Limiter) Release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	el, n := l.live(key, now)
	switch {
	case el == nil:
	case n <= 1:
		l.remove(el)
	default:
		e := entryOf(el)
		e.hits = e.hits[:n-1]
	}
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if el, ok := l.keys[key]; ok {
		l.remove(el)
	}
}

func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.keys)
}
