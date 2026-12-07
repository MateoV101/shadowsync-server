package meta

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestPrefixCollisionsInOneQuery(t *testing.T) {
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
	put := func(p string) error {
		_, err := s.Put(ctx, "acme", p, "alice", "e-"+p, 1, Precondition{}, allowAll)
		return err
	}
	deep := strings.Repeat("d/", 20)
	for _, p := range []string{"a/B/c.md", "x/y", deep + "Notes/n.md", deep + "file", "same/dir/one.md"} {
		if err := put(p); err != nil {
			t.Fatalf("seed %s: %v", p, err)
		}
	}
	for p, want := range map[string]string{
		"a/b/d.md":                  `folder "a/b" already exists as "a/B/c.md"`,
		"A/b/d.md":                  `folder "A" already exists as "a/B/c.md"`,
		"X/Y/z.md":                  `"x/y" is a file`,
		"x/y/z.md":                  `"x/y" is a file`,
		deep + "notes/m.md":         `already exists as "` + deep + `Notes/n.md"`,
		deep + "FILE/more/deep.md":  `"` + deep + `file" is a file`,
		deep + "File/" + "x/y/z.md": `"` + deep + `file" is a file`,
	} {
		err := put(p)
		if !errors.Is(err, ErrCaseCollision) || !strings.Contains(err.Error(), want) {
			t.Errorf("put %s: %v, want %s", p, err, want)
		}
	}
	for _, p := range []string{"same/dir/two.md", "a/B/e.md", deep + "Notes/o.md", strings.Repeat("z/", 31) + "z.md"} {
		if err := put(p); err != nil {
			t.Errorf("put %s: %v", p, err)
		}
	}
}
