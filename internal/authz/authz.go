package authz

import (
	"strings"

	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

type Op int

const (
	Read Op = iota
	Create
	Update
	Delete
)

func (o Op) String() string {
	return [...]string{"read", "create", "update", "delete"}[o]
}

type Role string

const (
	RoleOperator Role = "operator"
	RoleLead     Role = "lead"
	RoleViewer   Role = "viewer"
)

type Request struct {
	Actor string
	Role  Role
	Op    Op
	Path  string

	Owner string
}

type Decision struct {
	Allow  bool
	Reason string
}

func allow() Decision        { return Decision{Allow: true} }
func deny(r string) Decision { return Decision{Reason: r} }

func caseVariantOfReserved(p string) bool {
	f := pathnorm.Fold(p)
	for _, root := range []string{"operators", "facts", "context", "engagement"} {
		if (f == root || strings.HasPrefix(f, root+"/")) && !(p == root || strings.HasPrefix(p, root+"/")) {
			return true
		}
	}
	return f == pathnorm.Fold("README.md") && p != "README.md"
}
func under(p, dir string) bool { return strings.HasPrefix(p, dir+"/") }

func Decide(r Request) Decision {
	if r.Role != RoleOperator && r.Role != RoleLead && r.Role != RoleViewer {
		return deny("not a member of this engagement")
	}
	if pathnorm.Ignored(r.Path) {
		return deny("local-only path is never synced")
	}
	if caseVariantOfReserved(r.Path) {
		return deny("reserved folder must use its exact lowercase spelling")
	}
	if r.Op == Read {
		return allow()
	}
	if r.Role == RoleViewer {
		return deny("viewers are read-only")
	}

	switch {
	case under(r.Path, "operators"):
		rest := strings.TrimPrefix(r.Path, "operators/")
		owner, _, ok := strings.Cut(rest, "/")
		if !ok {
			return deny("files must live inside an operator folder")
		}
		if owner != r.Actor {
			return deny("operator folders are writable only by their owner")
		}
		return allow()

	case under(r.Path, "facts"):
		if r.Op != Delete || r.Role == RoleLead || (r.Owner != "" && r.Owner == r.Actor) {
			return allow()
		}
		return deny("facts pages can be deleted only by their creator or the engagement owner")

	case under(r.Path, "context"):
		if r.Op == Create || r.Role == RoleLead || (r.Owner != "" && r.Owner == r.Actor) {
			return allow()
		}
		return deny("context notes are editable only by their creator or the engagement owner")

	default:
		if r.Role == RoleLead {
			return allow()
		}
		return deny("only the engagement owner may write README.md, engagement/ and anything outside facts/, context/ and operators/")
	}
}
