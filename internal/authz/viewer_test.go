package authz

import "testing"

func TestViewerIsReadOnly(t *testing.T) {
	t.Parallel()
	paths := []string{"operators/val/notes/x.md", "operators/val/collected/raw/log/2026-11-18T10--abc.jsonl", "operators/bob/x.md",
		"facts/assets/hosts/10.0.0.5.md", "context/jira/x--val.md", "engagement/scope.md", "README.md", "x.md"}
	for _, p := range paths {
		if d := Decide(Request{Actor: "val", Role: RoleViewer, Op: Read, Path: p, Owner: "bob"}); !d.Allow {
			t.Errorf("viewer read %s denied: %s", p, d.Reason)
		}
		for _, op := range []Op{Create, Update, Delete} {
			for _, owner := range []string{"", "val"} {
				if d := Decide(Request{Actor: "val", Role: RoleViewer, Op: op, Path: p, Owner: owner}); d.Allow {
					t.Errorf("viewer %v %s (owner %q) allowed", op, p, owner)
				}
			}
		}
	}
}
