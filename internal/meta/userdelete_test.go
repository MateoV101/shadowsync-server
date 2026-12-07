package meta

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"
)

func TestBlockUnblockDeleteUser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, metatest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"admin", "alice", "bob"} {
		must(s.CreateUser(ctx, u, "h", u == "admin"))
	}
	must(s.CreateEngagement(ctx, "acme"))
	must(s.SetMember(ctx, "acme", "bob", authz.RoleLead))
	must(s.CreateTeam(ctx, "red", "admin"))
	must(s.AddTeamMember(ctx, "red", "alice"))
	must(s.AttachTeam(ctx, "acme", "red", authz.RoleOperator))
	role := func(op string) authz.Role {
		r, _ := s.Role(ctx, "acme", op)
		return r
	}
	if role("alice") != authz.RoleOperator {
		t.Fatalf("alice role %q", role("alice"))
	}

	if err := s.DeleteUser(ctx, "alice"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("delete unblocked user: %v", err)
	}
	if _, _, err := s.CreateEnrollCode(ctx, "alice", "laptop", time.Hour, "admin"); err != nil {
		t.Fatal(err)
	}
	must(s.RevokeUser(ctx, "alice"))
	if codes, err := s.PendingEnrollCodes(ctx, "alice"); err != nil || len(codes) != 0 {
		t.Fatalf("pending codes after block: %v %v", codes, err)
	}
	must(s.SetTemporaryPassword(ctx, "alice", "h2"))
	if role("alice") != "" {
		t.Fatalf("blocked alice keeps team role %q", role("alice"))
	}
	must(s.UnblockUser(ctx, "alice"))
	if role("alice") != authz.RoleOperator {
		t.Fatalf("unblocked alice role %q", role("alice"))
	}

	must(s.RevokeUser(ctx, "bob"))
	if err := s.DeleteUser(ctx, "bob"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("delete owner: %v", err)
	}

	must(s.RevokeUser(ctx, "alice"))
	must(s.DeleteUser(ctx, "alice"))
	if err := s.UnblockUser(ctx, "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unblock deleted: %v", err)
	}
	if err := s.SetTemporaryPassword(ctx, "alice", "h3"); !errors.Is(err, ErrRevoked) {
		t.Fatalf("reset deleted: %v", err)
	}

	if err := s.CreateUser(ctx, "alice", "h", false); !errors.Is(err, ErrExists) {
		t.Fatalf("name reuse: %v", err)
	}
	if _, err := s.GetConsoleUser(ctx, "alice"); err == nil {
		t.Fatal("deleted user can still sign in")
	}
	users, err := s.ListUsers(ctx)
	must(err)
	for _, u := range users {
		if u.Name == "alice" && (!u.Deleted || !u.Revoked) {
			t.Fatalf("alice listed as %+v", u)
		}
		if u.Name == "bob" && u.Deleted {
			t.Fatal("bob marked deleted")
		}
	}
	var n int
	must(s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM team_members WHERE operator='alice') + (SELECT COUNT(*) FROM member_grants WHERE operator='alice')`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d rows left for alice", n)
	}
}

func TestUserBytes(t *testing.T) {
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
	ok := func(*FileMeta) error { return nil }
	for i, sz := range []int64{100, 250} {
		if _, err := s.Put(ctx, "acme", "operators/bob/f"+string(rune('a'+i)), "bob", "e"+string(rune('a'+i)), sz, Precondition{}, ok); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Put(ctx, "acme", "operators/carol/x", "carol", "ec", 7, Precondition{}, ok); err != nil {
		t.Fatal(err)
	}
	if n, err := s.UserBytes(ctx, "bob"); err != nil || n != 350 {
		t.Fatalf("bob bytes %d %v", n, err)
	}
}
