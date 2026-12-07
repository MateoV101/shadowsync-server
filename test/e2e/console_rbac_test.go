package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

var adminRoutes = [][2]string{
	{"GET", "users"}, {"POST", "users"}, {"POST", "users/x/reset"}, {"POST", "users/x/admin"}, {"POST", "users/x/revoke"},
	{"GET", "audit/page"}, {"GET", "devices?operator=x"}, {"POST", "devices/x/y/revoke"},
	{"GET", "audit"}, {"POST", "maintenance/gc"}, {"POST", "engagements/acme/archive"}, {"POST", "engagements/acme/export"},
	{"GET", "jobs/x"}, {"GET", "exports/x"}, {"GET", "teams"}, {"POST", "teams"}, {"DELETE", "teams/x"},
	{"POST", "teams/x/members"}, {"DELETE", "teams/x/members/y"},
}

func reqBody(method string) any {
	if method == "POST" {
		return map[string]any{}
	}
	return nil
}

func TestConsoleUsersAndAccess(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	admin := h.adminConsole()
	carolPW := admin.want(201, "POST", "users", map[string]any{"name": "carol", "admin": true})["temporary_password"].(string)
	bobPW := admin.want(201, "POST", "users", map[string]any{"name": "bob"})["temporary_password"].(string)
	admin.want(201, "POST", "engagements", map[string]string{"id": "acme"})
	admin.want(201, "POST", "engagements", map[string]string{"id": "globex"})
	admin.want(200, "POST", "members", map[string]string{"engagement": "acme", "operator": "bob", "role": "operator"})
	if role, _ := h.Store.Role(ctx, "acme", "admin"); role != "lead" {
		t.Fatalf("creator isn't the owner: %q", role)
	}

	signIn := func(name, tmp, own string) *consoleClient {
		c := h.consoleClient()
		if code, o := c.login(name, tmp); code != 200 || o["must_change"] != true {
			t.Fatalf("%s first login: %d %v", name, code, o)
		}

		for _, r := range append(adminRoutes, [2]string{"GET", "engagements"}, [2]string{"GET", "metrics"}, [2]string{"GET", "engagements/acme/broadcasts"}) {
			if code, _ := c.do(r[0], r[1], reqBody(r[0]), nil); code != 403 {
				t.Fatalf("%s with temporary password: %s %s = %d, want 403", name, r[0], r[1], code)
			}
		}
		c.want(200, "POST", "password", map[string]string{"current": tmp, "new": own})
		if code, _ := c.login(name, own); code != 200 {
			t.Fatalf("%s login", name)
		}
		return c
	}
	bob := signIn("bob", bobPW, "bob's own long password")
	carol := signIn("carol", carolPW, "carol's own long password")

	for _, r := range adminRoutes {
		if code, _ := bob.do(r[0], r[1], reqBody(r[0]), nil); code != 403 {
			t.Fatalf("member: %s %s = %d, want 403", r[0], r[1], code)
		}
	}
	resp, err := bob.hc.Get(bob.base + "/console/api/engagements")
	must(t, err)
	var engs []struct{ ID string }
	must(t, json.NewDecoder(resp.Body).Decode(&engs))
	resp.Body.Close()
	if len(engs) != 1 || engs[0].ID != "acme" {
		t.Fatalf("member sees %+v", engs)
	}
	m := bob.want(200, "GET", "metrics?refresh=1", nil)
	if n := len(m["engagements"].([]any)); n != 1 || m["totals"].(map[string]any)["engagements"].(float64) != 1 {
		t.Fatalf("member metrics: %v", m)
	}
	carol.want(200, "GET", "users", nil)

	if code, _ := bob.do("POST", "engagements", map[string]string{"id": "bob-lab", "owner": "carol"}, nil); code != 400 {
		t.Fatalf("member naming another owner: %d", code)
	}
	bob.want(201, "POST", "engagements", map[string]string{"id": "bob-lab"})
	if role, _ := h.Store.Role(ctx, "bob-lab", "bob"); role != "lead" {
		t.Fatalf("member's own engagement: role %q", role)
	}

	dir := bob.want(200, "GET", "directory", nil)
	if len(dir["users"].([]any)) == 0 {
		t.Fatalf("directory: %v", dir)
	}
	bob.want(200, "POST", "members", map[string]string{"engagement": "bob-lab", "operator": "carol", "role": "viewer"})
	if role, _ := h.Store.Role(ctx, "bob-lab", "carol"); role != "viewer" {
		t.Fatalf("owner added carol: %q", role)
	}
	bob.want(200, "DELETE", "members?engagement=bob-lab&operator=carol", nil)
	if code, _ := bob.do("POST", "members", map[string]string{"engagement": "acme", "operator": "carol", "role": "operator"}, nil); code != 403 {
		t.Fatalf("operator changing acme's members: %d", code)
	}
	if code, _ := bob.do("DELETE", "members?engagement=acme&operator=bob", nil, nil); code != 403 {
		t.Fatalf("operator removing from acme: %d", code)
	}

	admin.want(200, "POST", "users/bob/admin", map[string]bool{"admin": true})
	bob.want(200, "GET", "users", nil)
	admin.want(200, "POST", "users/bob/admin", map[string]bool{"admin": false})
	bob.want(403, "GET", "users", nil)
	if o := bob.want(200, "GET", "me", nil); o["admin"] != false {
		t.Fatalf("bob me: %v", o)
	}

	admin.want(200, "POST", "users/bob/revoke", map[string]any{})
	bob.want(401, "GET", "me", nil)
	if code, _ := bob.login("bob", "bob's own long password"); code != 401 {
		t.Fatal("revoked user signs in")
	}
	code, reset := admin.do("POST", "users/bob/reset", map[string]any{}, nil)
	tmp, _ := reset["temporary_password"].(string)
	if code != 200 || tmp == "" {
		t.Fatalf("reset of a blocked user: %d", code)
	}
	if code, _ := bob.login("bob", tmp); code != 401 {
		t.Fatal("blocked user signs in with the reset password")
	}

	if code, _ := admin.do("POST", "users/admin/admin", map[string]bool{"admin": false}, nil); code != 400 {
		t.Fatalf("self-demote: %d", code)
	}
	if code, _ := admin.do("POST", "users/admin/revoke", map[string]any{}, nil); code != 400 {
		t.Fatalf("self-revoke: %d", code)
	}
	carol.want(200, "POST", "users/admin/admin", map[string]bool{"admin": false})
	if err := h.Store.SetUserAdmin(ctx, "carol", false); err == nil || !strings.Contains(err.Error(), "at least one admin") {
		t.Fatalf("demoting the last admin: %v", err)
	}
	if err := h.Store.RevokeUser(ctx, "carol"); err == nil || !strings.Contains(err.Error(), "at least one admin") {
		t.Fatalf("revoking the last admin: %v", err)
	}
	admin.want(403, "GET", "users", nil)

	r := carol.want(200, "POST", "users/admin/reset", map[string]any{})
	if code, o := h.consoleClient().login("admin", r["temporary_password"].(string)); code != 200 || o["must_change"] != true {
		t.Fatalf("reset login: %d %v", code, o)
	}
	admin.want(401, "GET", "me", nil)
	if !strings.Contains(h.auditRows(t), "create-user") || !strings.Contains(h.auditRows(t), "revoke-user") {
		t.Fatal("user actions not audited")
	}
}

func TestConsoleTeamsViewersAndCLIAdmin(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	con := h.adminConsole()
	con.issueCode("lead")
	con.issueCode("val")
	con.issueCode("bob")
	h.ownedEngagement(t, "acme", "lead")
	con.want(201, "POST", "teams", map[string]string{"name": "blue"})
	con.want(200, "POST", "teams/blue/members", map[string]string{"operator": "val"})
	if code, _ := con.do("POST", "members", map[string]string{"engagement": "acme", "team": "blue", "role": "lead"}, nil); code != 400 {
		t.Fatalf("team lead via console: %d", code)
	}
	con.want(200, "POST", "members", map[string]string{"engagement": "acme", "team": "blue", "role": "viewer"})
	con.want(200, "POST", "members", map[string]string{"engagement": "acme", "operator": "bob", "role": "viewer"})
	if role, _ := h.Store.Role(ctx, "acme", "val"); role != "viewer" {
		t.Fatalf("val via team: %q", role)
	}

	code, _ := con.do("GET", "engagements", nil, nil)
	if code != 200 {
		t.Fatal("list engagements")
	}
	resp, err := con.hc.Get(con.base + "/console/api/engagements")
	must(t, err)
	var engs []struct {
		ID     string            `json:"id"`
		Teams  map[string]string `json:"teams"`
		Grants []struct{ Operator, Source, Role string }
		State  string `json:"state"`
	}
	must(t, json.NewDecoder(resp.Body).Decode(&engs))
	resp.Body.Close()
	if len(engs) != 1 || engs[0].Teams["blue"] != "viewer" || engs[0].State != "active" || len(engs[0].Grants) != 3 {
		t.Fatalf("engagements: %+v", engs)
	}

	con.want(200, "DELETE", "teams/blue/members/val", nil)
	if role, _ := h.Store.Role(ctx, "acme", "val"); role != "" {
		t.Fatalf("val after team removal: %q", role)
	}

	con.want(200, "POST", "users/bob/admin", map[string]bool{"admin": true})
	if op, _ := h.Store.GetOperator(ctx, "bob"); !op.Admin {
		t.Fatal("bob not admin")
	}
	con.want(200, "POST", "users/bob/admin", map[string]bool{"admin": false})
	if op, _ := h.Store.GetOperator(ctx, "bob"); op.Admin {
		t.Fatal("bob still admin")
	}
	if code, _ := con.do("POST", "users/nobody/admin", map[string]bool{"admin": true}, nil); code != 404 {
		t.Fatalf("unknown operator admin: %d", code)
	}
}
