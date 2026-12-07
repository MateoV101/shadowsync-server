package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MateoV101/shadowsync-server/internal/meta"
)

func TestStatusFor(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		code int
		msg  string
		ok   bool
	}{
		{meta.ErrNotFound, 404, "not found", true},
		{fmt.Errorf("x: %w", meta.ErrNotFound), 404, "not found", true},
		{meta.ErrFrozen, 423, "engagement is archived (or being archived): it is read-only", true},
		{meta.ErrPrecondition, 412, meta.ErrPrecondition.Error(), true},
		{meta.ErrCursorExpired, 410, meta.ErrCursorExpired.Error(), true},
		{meta.ErrCaseCollision, 409, meta.ErrCaseCollision.Error(), true},
		{meta.ErrLastAdmin, 409, meta.ErrLastAdmin.Error(), true},
		{meta.ErrMembersFrozen, 409, meta.ErrMembersFrozen.Error(), true},
		{meta.ErrNoSuchTeam, 404, meta.ErrNoSuchTeam.Error(), true},
		{meta.ErrTeamRole, 400, meta.ErrTeamRole.Error(), true},
		{meta.ErrSetupCode, 401, meta.ErrSetupCode.Error(), true},
		{meta.ErrSetupDone, 409, meta.ErrSetupDone.Error(), true},
		{meta.ErrExists, 409, meta.ErrExists.Error(), true},
		{meta.ErrLastLead, 409, meta.ErrLastLead.Error(), true},
		{meta.ErrRevoked, 409, meta.ErrRevoked.Error(), true},
		{fmt.Errorf("%w: bad name", meta.ErrInvalidRequest), 400, "invalid request: bad name", true},
		{meta.ErrNotMember, 400, meta.ErrNotMember.Error(), true},
		{errors.New("disk on fire"), 500, "internal error", false},
	} {
		code, msg, ok := StatusFor(c.err)
		if code != c.code || msg != c.msg || ok != c.ok {
			t.Errorf("%v: got %d %q %v, want %d %q %v", c.err, code, msg, ok, c.code, c.msg, c.ok)
		}
	}
}

func TestRemoteIP(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "[::1]:4433"
	if got := RemoteIP(r); got != "::1" {
		t.Fatal(got)
	}
	r.RemoteAddr = "pipe"
	if got := RemoteIP(r); got != "pipe" {
		t.Fatal(got)
	}
}
