package meta

import (
	"context"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestPruneAudit(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, a := range []string{"login", "put", "delete"} {
		if err := s.Audit(ctx, AuditEntry{Actor: "alice", Action: a, Allowed: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.PruneAudit(ctx, time.Now().Add(-time.Hour)); err != nil || n != 0 {
		t.Fatalf("prune before the records: %d %v", n, err)
	}
	if n, err := s.PruneAudit(ctx, time.Now().Add(time.Hour)); err != nil || n != 3 {
		t.Fatalf("prune after the records: %d %v", n, err)
	}
	if rows, _ := s.RecentAudit(ctx, 10); len(rows) != 0 {
		t.Fatalf("left: %v", rows)
	}
}

func TestAuditStoresUnstorableText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Audit(ctx, AuditEntry{Actor: "alice", Action: "put", Path: "a\x00b\xffc.md", Reason: "bad\xfe", Allowed: false}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CountAudit(ctx, "put", false); err != nil || n != 1 {
		t.Fatalf("audit rows: %d %v", n, err)
	}
	var path string
	if err := s.db.QueryRowContext(ctx, `SELECT path FROM audit`).Scan(&path); err != nil || path != "a�b�c.md" {
		t.Fatalf("stored path %q %v", path, err)
	}
}
