package meta

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestCompleteSetupOnceAndRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(context.Background(), metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CompleteSetup(ctx, "X", "admin", "h"); !errors.Is(err, errNoSetupCode) {
		t.Fatalf("no code: %v", err)
	}
	if err := s.SetSetupCode(ctx, "GOOD-CODE"); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteSetup(ctx, "BAD", "admin", "h"); !errors.Is(err, ErrSetupCode) {
		t.Fatalf("bad code: %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = s.CompleteSetup(ctx, "GOOD-CODE", "admin"+string(rune('a'+i)), "h")
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrSetupDone) && !errors.Is(err, errNoSetupCode) {
			t.Fatalf("unexpected: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d concurrent setups succeeded", ok)
	}
	if need, _ := s.SetupNeeded(ctx); need {
		t.Fatal("still needs setup")
	}
}
