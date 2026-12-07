package meta

import (
	"context"
	"errors"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta/metatest"

	"github.com/MateoV101/shadowsync-server/internal/authz"
)

func rbacStore(t *testing.T) (*Store, string) {
	t.Helper()
	p := metatest.URL(t)
	s, err := Open(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, op := range []string{"lead", "alice", "bob", "carol", "eve"} {
		if err := s.EnsureOperator(context.Background(), op, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateEngagement(context.Background(), "acme"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(context.Background(), "acme", "lead", authz.RoleLead); err != nil {
		t.Fatal(err)
	}
	return s, p
}

func role(t *testing.T, s *Store, eng, op string) authz.Role {
	t.Helper()
	r, err := s.Role(context.Background(), eng, op)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTeamsAndGrants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := rbacStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.CreateTeam(ctx, "red", "admin"))
	if err := s.CreateTeam(ctx, "red", "admin"); !errors.Is(err, ErrExists) {
		t.Fatalf("dup team: %v", err)
	}
	if err := s.CreateTeam(ctx, "Bad Name", "admin"); err == nil {
		t.Fatal("invalid team name accepted")
	}
	must(s.AddTeamMember(ctx, "red", "alice"))
	if err := s.AttachTeam(ctx, "acme", "red", authz.RoleLead); !errors.Is(err, ErrTeamRole) {
		t.Fatalf("team granted lead: %v", err)
	}
	must(s.AttachTeam(ctx, "acme", "red", authz.RoleViewer))
	if r := role(t, s, "acme", "alice"); r != authz.RoleViewer {
		t.Fatalf("alice via team = %q", r)
	}

	must(s.AddTeamMember(ctx, "red", "bob"))
	if r := role(t, s, "acme", "bob"); r != authz.RoleViewer {
		t.Fatalf("bob joined later = %q", r)
	}

	must(s.SetMember(ctx, "acme", "alice", authz.RoleOperator))
	if r := role(t, s, "acme", "alice"); r != authz.RoleOperator {
		t.Fatalf("direct operator + team viewer = %q", r)
	}
	must(s.AttachTeam(ctx, "acme", "red", authz.RoleOperator))
	must(s.SetMember(ctx, "acme", "alice", authz.RoleViewer))
	if r := role(t, s, "acme", "alice"); r != authz.RoleOperator {
		t.Fatalf("team operator must win over direct viewer: %q", r)
	}
	must(s.DetachTeam(ctx, "acme", "red"))
	if r := role(t, s, "acme", "alice"); r != authz.RoleViewer {
		t.Fatalf("after detach alice = %q (direct viewer must remain)", r)
	}
	if r := role(t, s, "acme", "bob"); r != "" {
		t.Fatalf("after detach bob = %q", r)
	}

	must(s.AttachTeam(ctx, "acme", "red", authz.RoleViewer))
	must(s.SetMember(ctx, "acme", "bob", authz.RoleOperator))
	must(s.RemoveMember(ctx, "acme", "bob"))
	if r := role(t, s, "acme", "bob"); r != authz.RoleViewer {
		t.Fatalf("bob after direct removal = %q", r)
	}
	if err := s.RemoveMember(ctx, "acme", "bob"); !errors.Is(err, ErrNotMember) {
		t.Fatalf("second removal: %v", err)
	}

	must(s.RemoveTeamMember(ctx, "red", "bob"))
	if r := role(t, s, "acme", "bob"); r != "" {
		t.Fatalf("bob left team = %q", r)
	}

	must(s.AddTeamMember(ctx, "red", "eve"))
	if r := role(t, s, "acme", "eve"); r != authz.RoleViewer {
		t.Fatal("eve via team")
	}
	must(s.RevokeOperator(ctx, "eve"))
	if r := role(t, s, "acme", "eve"); r != "" {
		t.Fatalf("revoked eve via team = %q", r)
	}
	must(s.AddTeamMember(ctx, "red", "eve"))
	if r := role(t, s, "acme", "eve"); r != "" {
		t.Fatalf("revoked eve re-added = %q", r)
	}

	if err := s.RemoveMember(ctx, "acme", "lead"); !errors.Is(err, ErrLastLead) {
		t.Fatalf("remove last lead: %v", err)
	}
	if err := s.SetMember(ctx, "acme", "lead", authz.RoleViewer); !errors.Is(err, ErrLastLead) {
		t.Fatalf("demote last lead: %v", err)
	}
	must(s.SetMember(ctx, "acme", "carol", authz.RoleLead))
	must(s.SetMember(ctx, "acme", "lead", authz.RoleOperator))

	must(s.DeleteTeam(ctx, "red"))
	if r := role(t, s, "acme", "alice"); r != authz.RoleViewer {
		t.Fatalf("alice after team delete = %q", r)
	}
	teams, _ := s.ListTeams(ctx)
	if len(teams) != 0 {
		t.Fatalf("teams after delete: %+v", teams)
	}
	if err := s.AddTeamMember(ctx, "red", "alice"); !errors.Is(err, ErrNoSuchTeam) {
		t.Fatalf("add to deleted team: %v", err)
	}
}

func TestCreateOwnedEngagementIsAtomic(t *testing.T) {
	t.Parallel()
	s, _ := rbacStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'refused'; END$$`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON member_grants FOR EACH ROW EXECUTE FUNCTION refuse()`); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOwnedEngagement(ctx, "beta", "alice"); err == nil {
		t.Fatal("owner grant failed but creation succeeded")
	}
	if ok, err := s.EngagementExists(ctx, "beta"); err != nil || ok {
		t.Fatalf("an owner-less engagement was left behind: %v %v", ok, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER refuse ON member_grants`); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOwnedEngagement(ctx, "beta", "alice"); err != nil {
		t.Fatal(err)
	}
	if r := role(t, s, "beta", "alice"); r != authz.RoleLead {
		t.Fatalf("creator's role %q", r)
	}
	if err := s.CreateOwnedEngagement(ctx, "beta", "bob"); !errors.Is(err, ErrExists) {
		t.Fatalf("second create: %v", err)
	}
}
