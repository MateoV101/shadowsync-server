package meta

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestChangeFeedNeverSkipsUnderConcurrentWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateEngagement(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	const writers, each = 8, 40
	seen := map[int64]bool{}
	var cursor int64
	poll := func() {
		for {
			ch, next, more, err := s.Changes(ctx, "acme", cursor, 1000)
			if err != nil {
				t.Error(err)
				return
			}
			for _, c := range ch {
				if seen[c.Seq] {
					t.Errorf("seq %d seen twice", c.Seq)
				}
				seen[c.Seq] = true
			}
			cursor = next
			if !more {
				return
			}
		}
	}
	var wg sync.WaitGroup
	done := make(chan struct{})
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				p := fmt.Sprintf("operators/w%d/f%d.md", w, i)
				if _, err := s.Put(ctx, "acme", p, "alice", fmt.Sprintf("e%d-%d", w, i), 1, Precondition{}, allowAll); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	go func() { wg.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		poll()
	}
	poll()
	if len(seen) != writers*each {
		t.Fatalf("the feed showed %d changes, %d were written", len(seen), writers*each)
	}
}

func TestCaseCollisionUnderConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateEngagement(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	names := []string{"Note.md", "NOTE.md", "note.md", "nOte.md", "noTe.md", "notE.md", "NoTe.md", "nOTE.md"}
	var mu sync.Mutex
	won, lost := 0, 0
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Go(func() {
			_, err := s.Put(ctx, "acme", "operators/alice/"+n, "alice", "e", 1, Precondition{}, allowAll)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.Is(err, ErrCaseCollision):
				lost++
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won != 1 || lost != len(names)-1 {
		t.Fatalf("won %d, lost %d", won, lost)
	}
}
