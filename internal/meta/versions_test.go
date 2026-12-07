package meta

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestVersionsSurviveCompactionAndReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := metatest.URL(t)
	s, err := Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateEngagement(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	put := func(path, etag string) {
		t.Helper()
		if _, err := s.Put(ctx, "acme", path, "alice", etag, 1, Precondition{}, allowAll); err != nil {
			t.Fatal(err)
		}
	}
	put("a.md", "e1")
	put("a.md", "e2")
	put("b.md", "e3")
	if _, err := s.Delete(ctx, "acme", "b.md", "alice", Precondition{}, allowAll); err != nil {
		t.Fatal(err)
	}
	head, _ := s.Head(ctx)
	if err := s.Compact(ctx, "acme", head); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store) {
		t.Helper()
		v, err := s.Versions(ctx, "acme", []string{"a.md", "b.md", "never.md"})
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(v["a.md"])
		if fmt.Sprint(v["a.md"]) != "[e1 e2]" || fmt.Sprint(v["b.md"]) != "[e3]" || len(v["never.md"]) != 0 {
			t.Fatalf("versions: %v", v)
		}
		if other, _ := s.Versions(ctx, "other", []string{"a.md"}); len(other) != 0 {
			t.Fatalf("versions leak across engagements: %v", other)
		}
	}
	check(s)
	s.Close()
	s, err = Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check(s)
	many := make([]string, MaxHistoryPaths+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	if _, err := s.Versions(ctx, "acme", many); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("over the limit: %v", err)
	}
}

func allowAll(*FileMeta) error { return nil }
