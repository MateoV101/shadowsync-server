package e2e

import (
	"bytes"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/storage"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestEngagementMetrics(t *testing.T) {
	t.Parallel()
	for _, plain := range []bool{false, true} {
		h := Start(t, Options{Plaintext: plain})
		_, ops := h.Engagement("acme", "alice", "bob")
		put := func(op, p string, n int, fill byte) {
			_, err := ops[op].Put(ctx, "acme", p, bytes.Repeat([]byte{fill}, n), client.PutOptions{})
			must(t, err)
		}
		put("alice", "operators/alice/a.bin", 1000, 'a')
		put("alice", "operators/alice/a.bin", 3000, 'b')
		put("bob", "operators/bob/b.bin", 500, 'c')
		put("bob", "operators/bob/dup.bin", 500, 'c')
		ms, tot, err := h.Server.Metrics(ctx, true)
		must(t, err)
		var m = ms[0]
		for _, x := range ms {
			if x.ID == "acme" {
				m = x
			}
		}
		size := func(n int64) int64 {
			if plain {
				return n
			}
			return storage.CiphertextSize(n)
		}
		if m.Files != 3 || m.LiveBytes != 4000 || m.PerOperator["alice"] != 3000 || m.PerOperator["bob"] != 1000 {
			t.Fatalf("plain=%v content metrics: %+v", plain, m)
		}
		if m.StoredObjects != 3 || m.StoredBytes != size(1000)+size(3000)+size(500) {
			t.Fatalf("plain=%v stored: %d objects %d bytes", plain, m.StoredObjects, m.StoredBytes)
		}
		if m.Reclaimable != size(1000) || tot.Reclaimable != size(1000) || m.Encrypted == plain {
			t.Fatalf("plain=%v reclaimable %d (want %d), totals %+v", plain, m.Reclaimable, size(1000), tot)
		}
		if m.Members != 3 || m.LastWrite.IsZero() || m.Changes != 4 {
			t.Fatalf("plain=%v misc: %+v", plain, m)
		}

		gcCount(t, h, 0)
		ms, _, _ = h.Server.Metrics(ctx, true)
		for _, x := range ms {
			if x.ID == "acme" && x.Reclaimable != 0 {
				t.Fatalf("after gc reclaimable %d", x.Reclaimable)
			}
		}

		con := h.adminConsole()
		out := con.want(200, "GET", "metrics?refresh=1", nil)
		if out["totals"].(map[string]any)["live_bytes"].(float64) != 4000 {
			t.Fatalf("console metrics: %v", out["totals"])
		}
	}
}
