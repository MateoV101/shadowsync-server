package meta

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func openBroadcastStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, e := range []string{"acme", "globex"} {
		if err := s.CreateEngagement(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func post(t *testing.T, s *Store, eng, title string) Broadcast {
	t.Helper()
	b, err := s.AddBroadcast(context.Background(), eng, Broadcast{Operator: "alice", Device: "dev1", Kind: "note", Severity: "info", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ids(bs []Broadcast) []int64 {
	out := []int64{}
	for i := range bs {
		out = append(out, bs[i].ID)
	}
	return out
}

func eqIDs(a []int64, b ...int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBroadcastIDsAndList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openBroadcastStore(t)
	for i := range 5 {
		if b := post(t, s, "acme", "a"); b.ID != int64(i+1) {
			t.Fatalf("acme id %d, want %d", b.ID, i+1)
		}
	}
	b := post(t, s, "globex", "  g\tone  ")
	if b.ID != 1 || b.Title != "g one" || b.Operator != "alice" || b.Device != "dev1" || b.CreatedAt.Location() != time.UTC {
		t.Fatalf("globex first: %+v", b)
	}
	got, latest, err := s.ListBroadcasts(ctx, "acme", 0, 0)
	if err != nil || latest != 5 || !eqIDs(ids(got), 1, 2, 3, 4, 5) {
		t.Fatalf("list all: %v %d %v", ids(got), latest, err)
	}
	got, latest, _ = s.ListBroadcasts(ctx, "acme", 2, 2)
	if latest != 5 || !eqIDs(ids(got), 3, 4) {
		t.Fatalf("after 2 limit 2: %v %d", ids(got), latest)
	}
	got, _, _ = s.ListBroadcasts(ctx, "acme", -1, 2)
	if !eqIDs(ids(got), 4, 5) {
		t.Fatalf("latest 2: %v", ids(got))
	}
	got, latest, _ = s.ListBroadcasts(ctx, "acme", 5, 10)
	if latest != 5 || len(got) != 0 || got == nil {
		t.Fatalf("after latest: %#v %d", got, latest)
	}
	got, latest, _ = s.ListBroadcasts(ctx, "initech", -1, 10)
	if latest != 0 || len(got) != 0 {
		t.Fatalf("unknown engagement: %v %d", got, latest)
	}
	g, _, _ := s.ListBroadcasts(ctx, "globex", 0, 10)
	if !eqIDs(ids(g), 1) || g[0].Title != "g one" {
		t.Fatalf("globex list: %+v", g)
	}
}

func TestBroadcastFrozen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openBroadcastStore(t)
	post(t, s, "acme", "before")
	if err := s.SetEngagementState(ctx, "acme", StateActive, StateArchiving); err != nil {
		t.Fatal(err)
	}
	_, err := s.AddBroadcast(ctx, "acme", Broadcast{Operator: "alice", Device: "d", Kind: "note", Severity: "info", Title: "during"})
	if !errors.Is(err, ErrFrozen) {
		t.Fatalf("while archiving: %v", err)
	}
	got, latest, _ := s.ListBroadcasts(ctx, "acme", 0, 0)
	if latest != 1 || len(got) != 1 {
		t.Fatalf("after refused write: %v %d", ids(got), latest)
	}
	post(t, s, "globex", "other engagements still work")
}

func TestPruneBroadcasts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openBroadcastStore(t)
	base := time.Now()
	s.SetClock(func() time.Time { return base.Add(-48 * time.Hour) })
	post(t, s, "acme", "old 1")
	post(t, s, "acme", "old 2")
	post(t, s, "globex", "old g")
	s.SetClock(func() time.Time { return base })
	post(t, s, "acme", "new")
	n, err := s.PruneBroadcasts(ctx, base.Add(-24*time.Hour))
	if err != nil || n != 3 {
		t.Fatalf("prune: %d %v", n, err)
	}
	got, latest, _ := s.ListBroadcasts(ctx, "acme", 0, 0)
	if latest != 3 || !eqIDs(ids(got), 3) {
		t.Fatalf("acme after prune: %v %d", ids(got), latest)
	}
	got, latest, _ = s.ListBroadcasts(ctx, "globex", 0, 0)
	if latest != 1 || len(got) != 0 {
		t.Fatalf("globex after prune: %v %d", ids(got), latest)
	}
	if b := post(t, s, "globex", "next"); b.ID != 2 {
		t.Fatalf("id after pruning everything: %d, want 2", b.ID)
	}
}

func TestNormalizeBroadcast(t *testing.T) {
	t.Parallel()
	ok := Broadcast{Kind: "finding", Severity: "high", Title: "SQLi", Body: "line 1\nline\t2", Path: "facts/findings/x.md", Agent: "claude"}
	b, err := NormalizeBroadcast(ok)
	if err != nil || b.Body != "line 1\nline 2" {
		t.Fatalf("valid: %+v %v", b, err)
	}
	bad := map[string]func(*Broadcast){
		"kind":           func(b *Broadcast) { b.Kind = "Finding" },
		"severity":       func(b *Broadcast) { b.Severity = "urgent" },
		"agent":          func(b *Broadcast) { b.Agent = "gemini" },
		"empty title":    func(b *Broadcast) { b.Title = "  \t " },
		"long title":     func(b *Broadcast) { b.Title = strings.Repeat("é", 121) },
		"newline title":  func(b *Broadcast) { b.Title = "a\nb" },
		"trailing CR":    func(b *Broadcast) { b.Title = "x\r" },
		"leading LF":     func(b *Broadcast) { b.Title = "\nx" },
		"leading NEL":    func(b *Broadcast) { b.Title = "\u0085x" },
		"long body":      func(b *Broadcast) { b.Body = strings.Repeat("x", 1001) },
		"CR body":        func(b *Broadcast) { b.Body = "a\r\nb" },
		"C1 body":        func(b *Broadcast) { b.Body = "a\u0085b" },
		"NUL title":      func(b *Broadcast) { b.Title = "a\x00b" },
		"DEL title":      func(b *Broadcast) { b.Title = "a\x7fb" },
		"bidi title":     func(b *Broadcast) { b.Title = "abc\u202etxt.exe" },
		"ALM body":       func(b *Broadcast) { b.Body = "a\u061cb" },
		"LRM title":      func(b *Broadcast) { b.Title = "a\u200eb" },
		"isolate body":   func(b *Broadcast) { b.Body = "a\u2066b" },
		"absolute path":  func(b *Broadcast) { b.Path = "/etc/passwd" },
		"traversal path": func(b *Broadcast) { b.Path = "facts/../x.md" },
		"dirty path":     func(b *Broadcast) { b.Path = "facts//x.md" },
		"ignored path":   func(b *Broadcast) { b.Path = ".obsidian/x.json" },
		"long path":      func(b *Broadcast) { b.Path = strings.Repeat("a/", 150) + "b" },
		"ALM path":       func(b *Broadcast) { b.Path = "facts/a\u061cb.md" },
		"invalid UTF-8":  func(b *Broadcast) { b.Body = "a\xffb" },
	}
	for name, mod := range bad {
		b := ok
		mod(&b)
		if _, err := NormalizeBroadcast(b); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}

	for _, r := range []rune{0xE0000, 0xE0001, 0xE0041, 0xE007F, 0xE0100, 0xE01EF, 0x2060, 0x2061, 0x2064,
		0x200B, 0xFEFF, 0x00AD, 0x180E, 0x115F, 0x1160, 0x3164, 0x2028, 0x2029,
		0x200C, 0x206A, 0x206F, 0xFE00, 0xFE0E, 0x180B, 0x180F, 0xFFA0, 0x1D173, 0xFFF9, 0x034F, 0x17B4, 0xE0080, 0xE0FFF, 0xE000, 0xF0000} {
		for _, field := range []string{"title", "body", "path"} {
			b := ok
			s := "a" + string(r) + "b"
			switch field {
			case "title":
				b.Title = s
			case "body":
				b.Body = "line 1\n" + s
			case "path":
				b.Path = "facts/" + s + ".md"
			}
			_, err := NormalizeBroadcast(b)
			if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), field+" contains an invisible") {
				t.Errorf("%U in %s: %v", r, field, err)
			}
		}
	}

	b = ok
	b.Title = "\u3164"
	if _, err := NormalizeBroadcast(b); err == nil || !strings.Contains(err.Error(), "invisible") {
		t.Errorf("filler-only title: %v", err)
	}

	for _, title := range []string{"⚠️ SQLi in /api/orders", "👩\u200d💻 on it", "🏳️\u200d🌈", "👨\u200d👩\u200d👧\u200d👦"} {
		b := ok
		b.Title, b.Body, b.Path = title, title, "facts/⚠️-👩\u200d💻.md"
		got, err := NormalizeBroadcast(b)
		if err != nil || got.Title != title || got.Body != title {
			t.Errorf("emoji %q: %+v %v", title, got, err)
		}
	}

	b = ok
	b.Title, b.Body, b.Path, b.Agent = strings.Repeat("é", 120), strings.Repeat("ü", 1000), "", ""
	if _, err := NormalizeBroadcast(b); err != nil {
		t.Fatalf("at limits: %v", err)
	}
}

func TestBroadcastDailyCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := openBroadcastStore(t)
	base := time.Unix(time.Now().Unix(), 0)
	s.SetClock(func() time.Time { return base })

	if _, err := s.db.ExecContext(ctx, `INSERT INTO broadcasts(engagement, id, operator, device_id, kind, severity, title, created_at)
		SELECT 'acme', g, 'alice', 'dev1', 'note', 'info', 'old', ? FROM generate_series(1, ?) g`, base.Unix()-3600, BroadcastDailyMax-1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO broadcast_seq VALUES('acme', ?)`, BroadcastDailyMax-1); err != nil {
		t.Fatal(err)
	}
	if b := post(t, s, "acme", "500th"); b.ID != BroadcastDailyMax {
		t.Fatalf("500th id %d", b.ID)
	}
	_, err := s.AddBroadcast(ctx, "acme", Broadcast{Operator: "alice", Device: "dev2", Kind: "note", Severity: "info", Title: "501st"})
	if !errors.Is(err, ErrBroadcastQuota) || !strings.Contains(err.Error(), "500 per 24 hours") {
		t.Fatalf("501st: %v", err)
	}
	if _, latest, _ := s.ListBroadcasts(ctx, "acme", -1, 1); latest != BroadcastDailyMax {
		t.Fatalf("a refused post used an id: latest %d", latest)
	}

	if _, err := s.AddBroadcast(ctx, "acme", Broadcast{Operator: "bob", Device: "d", Kind: "note", Severity: "info", Title: "bob"}); err != nil {
		t.Fatal(err)
	}
	post(t, s, "globex", "elsewhere")

	s.SetClock(func() time.Time { return base.Add(23*time.Hour - time.Second) })
	if _, err := s.AddBroadcast(ctx, "acme", Broadcast{Operator: "alice", Device: "d", Kind: "note", Severity: "info", Title: "x"}); !errors.Is(err, ErrBroadcastQuota) {
		t.Fatalf("just inside the window: %v", err)
	}

	s.SetClock(func() time.Time { return base.Add(23 * time.Hour) })
	post(t, s, "acme", "next day")
}
