package e2e

import (
	"strings"
	"testing"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestPathDepthCapped(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	ok := "operators/alice/" + strings.Repeat("d/", 29) + "x.md"
	_, err := alice.Put(ctx, "acme", ok, []byte("x"), client.PutOptions{})
	must(t, err)
	_, err = alice.Put(ctx, "acme", "operators/alice/d/"+strings.Repeat("d/", 29)+"x.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 400, "33 levels")
	if !strings.Contains(err.Error(), "more than 32 levels deep") {
		t.Fatalf("unclear error: %v", err)
	}
}
