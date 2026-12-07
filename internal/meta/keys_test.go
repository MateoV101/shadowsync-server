package meta

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestKeyring(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(context.Background(), metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	kek := bytes.Repeat([]byte{7}, 32)
	kr, err := s.OpenKeyring(ctx, kek)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([][]byte, 8)
	errs := make([]error, 8)
	for i := range got {
		wg.Add(1)
		go func(i int) { defer wg.Done(); got[i], errs[i] = kr.DEK(ctx, "acme") }(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	for _, g := range got {
		if !bytes.Equal(g, got[0]) || len(g) != 32 {
			t.Fatal("DEK differs between calls")
		}
	}
	other, _ := kr.DEK(ctx, "globex")
	if bytes.Equal(other, got[0]) {
		t.Fatal("engagements share a DEK")
	}

	kr2, err := s.OpenKeyring(ctx, kek)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := kr2.DEK(ctx, "acme"); !bytes.Equal(d, got[0]) {
		t.Fatal("DEK changed across restart")
	}

	if _, err := s.OpenKeyring(ctx, bytes.Repeat([]byte{8}, 32)); !errors.Is(err, ErrWrongMasterKey) {
		t.Fatalf("wrong kek: %v", err)
	}
	if _, err := s.OpenKeyring(ctx, []byte("short")); err == nil {
		t.Fatal("short kek accepted")
	}
}
