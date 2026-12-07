package api

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
)

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		httpx.Error(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	release, ok := s.hub.acquire(identity(r).DeviceID)
	if !ok {
		httpx.Error(w, http.StatusTooManyRequests, "too many open event streams for this device")
		return
	}
	defer release()
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	deadline := func() { _ = rc.SetWriteDeadline(time.Now().Add(30 * time.Second)) }
	deadline()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	ch, cancel := s.hub.subscribe(eng)
	defer cancel()

	fmt.Fprint(w, "event: hello\ndata: 0\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	end := time.NewTimer(s.cfg.EventsMaxAge)
	defer end.Stop()
	for {
		deadline()
		select {
		case <-end.C:
			return
		case <-r.Context().Done():
			return
		case ev := <-ch:
			switch ev.kind {
			case eventBroadcast:

				fmt.Fprintf(w, "event: broadcast\ndata: %d\n\n", ev.id)
			default:

				fmt.Fprint(w, "event: seq\ndata: 0\n\n")
			}
			fl.Flush()
		case <-ping.C:
			if !s.stillAllowed(r, eng) {
				return
			}
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

const (
	eventSeq       = "seq"
	eventBroadcast = "broadcast"
)

type hubEvent struct {
	kind string
	id   int64
}

type hub struct {
	mu      sync.Mutex
	subs    map[string]map[chan hubEvent]struct{}
	streams map[string]int
}

const MaxStreamsPerDevice = 16

func newHub() *hub {
	return &hub{subs: map[string]map[chan hubEvent]struct{}{}, streams: map[string]int{}}
}

func (h *hub) acquire(device string) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.streams[device] >= MaxStreamsPerDevice {
		return nil, false
	}
	h.streams[device]++
	return func() {
		h.mu.Lock()
		if h.streams[device]--; h.streams[device] <= 0 {
			delete(h.streams, device)
		}
		h.mu.Unlock()
	}, true
}

func (h *hub) subscribe(eng string) (chan hubEvent, func()) {
	ch := make(chan hubEvent, 64)
	h.mu.Lock()
	if h.subs[eng] == nil {
		h.subs[eng] = map[chan hubEvent]struct{}{}
	}
	h.subs[eng][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[eng], ch)
		h.mu.Unlock()
	}
}

func (h *hub) publish(eng string, ev hubEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[eng] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Server) stillAllowed(r *http.Request, eng string) bool {
	id := identity(r)
	if err := s.store.CheckIdentity(r.Context(), id.Operator, id.DeviceID, r.TLS.VerifiedChains[0][0].SerialNumber.Text(16)); err != nil {
		return false
	}
	role, err := s.store.Role(r.Context(), eng, id.Operator)
	return err == nil && role != ""
}
