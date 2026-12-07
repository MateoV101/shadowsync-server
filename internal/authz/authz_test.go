package authz

import "testing"

func TestDecideTable(t *testing.T) {
	t.Parallel()
	const (
		A, B, L = "alice", "bob", "lead"
	)
	type tc struct {
		name  string
		actor string
		role  Role
		op    Op
		path  string
		owner string
		want  bool
	}
	cases := []tc{

		{"non-member read", A, "", Read, "facts/x.md", "", false},
		{"non-member write own", A, "", Create, "operators/alice/x.md", "", false},

		{"read own", A, RoleOperator, Read, "operators/alice/x.md", "", true},
		{"read other operator", A, RoleOperator, Read, "operators/bob/x.md", "", true},
		{"read scope", A, RoleOperator, Read, "engagement/scope.md", "", true},
		{"read local-only", A, RoleOperator, Read, ".obsidian/app.json", "", false},

		{"create own", A, RoleOperator, Create, "operators/alice/notes/x.md", "", true},
		{"update own", A, RoleOperator, Update, "operators/alice/notes/x.md", A, true},
		{"delete own", A, RoleOperator, Delete, "operators/alice/notes/x.md", A, true},

		{"create in other", B, RoleOperator, Create, "operators/alice/notes/x.md", "", false},
		{"update other", B, RoleOperator, Update, "operators/alice/notes/x.md", A, false},
		{"delete other", B, RoleOperator, Delete, "operators/alice/notes/x.md", A, false},
		{"lead update other", L, RoleLead, Update, "operators/alice/notes/x.md", A, false},
		{"lead create in other", L, RoleLead, Create, "operators/alice/x.md", "", false},
		{"prefix trick", A, RoleOperator, Create, "operators/alice2/x.md", "", false},
		{"bare operators file", A, RoleOperator, Create, "operators/alice", "", false},

		{"op create scope", A, RoleOperator, Create, "engagement/scope.md", "", false},
		{"op update scope", A, RoleOperator, Update, "engagement/scope.md", L, false},
		{"op update objective", A, RoleOperator, Update, "engagement/objective.md", L, false},
		{"op update readme", A, RoleOperator, Update, "README.md", L, false},
		{"lead update scope", L, RoleLead, Update, "engagement/scope.md", L, true},
		{"lead create report", L, RoleLead, Create, "engagement/report/draft.md", "", true},
		{"lead create readme", L, RoleLead, Create, "README.md", "", true},

		{"create fact", A, RoleOperator, Create, "facts/assets/hosts/10.0.0.5.md", "", true},
		{"update own fact", A, RoleOperator, Update, "facts/assets/hosts/10.0.0.5.md", A, true},
		{"update others fact", B, RoleOperator, Update, "facts/assets/hosts/10.0.0.5.md", A, true},
		{"update unknown-owner fact", B, RoleOperator, Update, "facts/findings/x.md", "", true},
		{"delete own fact", A, RoleOperator, Delete, "facts/findings/x.md", A, true},
		{"delete others fact", B, RoleOperator, Delete, "facts/findings/x.md", A, false},
		{"lead delete others fact", L, RoleLead, Delete, "facts/findings/x.md", A, true},

		{"create context", A, RoleOperator, Create, "context/confluence/network--alice.md", "", true},
		{"update own context", A, RoleOperator, Update, "context/confluence/network--alice.md", A, true},
		{"update others context", B, RoleOperator, Update, "context/confluence/network--alice.md", A, false},
		{"delete others context", B, RoleOperator, Delete, "context/confluence/network--alice.md", A, false},
		{"lead update others context", L, RoleLead, Update, "context/confluence/network--alice.md", A, true},

		{"op create old shared", A, RoleOperator, Create, "shared/findings/x--alice.md", "", false},

		{"op create root", A, RoleOperator, Create, "random.md", "", false},
		{"lead create root", L, RoleLead, Create, "random.md", "", true},
		{"obsidian config", L, RoleLead, Create, ".obsidian/app.json", "", false},
		{"claude config", A, RoleOperator, Create, ".claude/settings.json", "", false},
		{"trash", A, RoleOperator, Create, ".trash/x.md", "", false},

		{"engagement case variant", L, RoleLead, Create, "Engagement/scope.md", "", false},
		{"readme case variant", L, RoleLead, Create, "readme.md", "", false},
		{"facts case variant", A, RoleOperator, Create, "Facts/x.md", "", false},
		{"context case variant", A, RoleOperator, Create, "CONTEXT/x.md", "", false},
		{"operators case variant by lead", L, RoleLead, Create, "Operators/bob/x.md", "", false},
		{"operators case variant by owner", B, RoleOperator, Create, "OPERATORS/bob/x.md", "", false},
		{"long-s facts", A, RoleOperator, Create, "ſacts/x.md", "", false},
		{"owner folder case variant", B, RoleOperator, Create, "operators/Bob/x.md", "", false},
		{"obsidian case variant", A, RoleOperator, Create, ".Obsidian/app.json", "", false},
		{"read case variant", A, RoleOperator, Read, "Operators/bob/x.md", "", false},
	}
	for _, c := range cases {
		d := Decide(Request{Actor: c.actor, Role: c.role, Op: c.op, Path: c.path, Owner: c.owner})
		if d.Allow != c.want {
			t.Errorf("%s: %s %s by %s(%s) = %v (%s), want %v", c.name, c.op, c.path, c.actor, c.role, d.Allow, d.Reason, c.want)
		}
		if !d.Allow && d.Reason == "" {
			t.Errorf("%s: denial without reason", c.name)
		}
	}
}
