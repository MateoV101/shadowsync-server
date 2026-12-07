package api

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestWriteBroadcasts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := meta.Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, tc := range []struct {
		eng string
		n   int
	}{{"none", 0}, {"one", 1}, {"page", meta.BroadcastListMax}, {"over", meta.BroadcastListMax + 1}, {"two", 2 * meta.BroadcastListMax}} {
		if err := store.CreateEngagement(ctx, tc.eng); err != nil {
			t.Fatal(err)
		}
		for i := range tc.n {
			if _, err := store.AddBroadcast(ctx, tc.eng, meta.Broadcast{Operator: "alice", Device: "d", Kind: "note", Severity: "info",
				Title: "t" + strconv.Itoa(i+1)}); err != nil {
				t.Fatal(err)
			}
		}
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		n, err := writeBroadcasts(ctx, store, zw, tc.eng)
		if err != nil || n != tc.n {
			t.Fatalf("%s: wrote %d, %v; want %d", tc.eng, n, err, tc.n)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		if tc.n == 0 {
			if len(zr.File) != 0 {
				t.Fatalf("none: %d entries", len(zr.File))
			}
			continue
		}
		if len(zr.File) != 1 || zr.File[0].Name != broadcastsName {
			t.Fatalf("%s: entries %v", tc.eng, zr.File)
		}
		rc, err := zr.File[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(rc)
		lines := 0
		for sc.Scan() {
			var b meta.Broadcast
			if err := json.Unmarshal(sc.Bytes(), &b); err != nil {
				t.Fatal(err)
			}
			lines++
			if b.ID != int64(lines) || b.Title != "t"+strconv.Itoa(lines) {
				t.Fatalf("%s line %d: %+v", tc.eng, lines, b)
			}
		}
		rc.Close()
		if lines != tc.n {
			t.Fatalf("%s: %d lines, want %d", tc.eng, lines, tc.n)
		}
	}
}
