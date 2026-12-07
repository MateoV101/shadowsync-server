package console

import (
	"net/http"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
)

func (c *Console) handleOperatorAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Admin bool `json:"admin"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := r.PathValue("name")
	if name == user(r).Username && !req.Admin {
		httpx.Error(w, http.StatusBadRequest, "ask another admin to remove your admin rights")
		return
	}
	err := c.store.SetUserAdmin(r.Context(), name, req.Admin)
	c.audit(r, "user-admin", name, err == nil, map[bool]string{true: "granted", false: "removed"}[req.Admin]+" "+errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"name": name, "admin": req.Admin})
}

func (c *Console) handleListTeams(w http.ResponseWriter, r *http.Request) {
	ts, err := c.store.ListTeams(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ts)
}

func (c *Console) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	err := c.store.CreateTeam(r.Context(), req.Name, "console:"+user(r).Username)
	c.audit(r, "create-team", req.Name, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"name": req.Name})
}

func (c *Console) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	t := r.PathValue("team")
	err := c.store.DeleteTeam(r.Context(), t)
	c.audit(r, "delete-team", t, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *Console) handleAddTeamMember(w http.ResponseWriter, r *http.Request) {
	t := r.PathValue("team")
	var req struct {
		Operator string `json:"operator"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if op, err := c.store.GetOperator(r.Context(), req.Operator); err != nil || op.Revoked {
		httpx.Error(w, http.StatusBadRequest, "operator must exist and be active")
		return
	}
	err := c.store.AddTeamMember(r.Context(), t, req.Operator)
	c.audit(r, "team-add", t+"/"+req.Operator, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *Console) handleRemoveTeamMember(w http.ResponseWriter, r *http.Request) {
	t, op := r.PathValue("team"), r.PathValue("op")
	err := c.store.RemoveTeamMember(r.Context(), t, op)
	c.audit(r, "team-remove", t+"/"+op, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *Console) canManage(w http.ResponseWriter, r *http.Request, eng, action string) bool {
	u := user(r)
	if u.Admin {
		return true
	}
	if role, err := c.store.Role(r.Context(), eng, u.Username); err == nil && role == authz.RoleLead {
		return true
	}
	c.audit(r, action, eng, false, "not an owner of "+eng)
	httpx.Error(w, http.StatusForbidden, "only the engagement's owners and admins can change its members")
	return false
}

func (c *Console) handleDirectory(w http.ResponseWriter, r *http.Request) {
	us, err := c.store.ListUsers(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	ts, err := c.store.ListTeams(r.Context())
	if err != nil {
		c.storeError(w, err)
		return
	}
	type user struct {
		Name string `json:"name"`
	}
	type team struct {
		Name    string   `json:"name"`
		Members []string `json:"members"`
	}
	out := struct {
		Users []user `json:"users"`
		Teams []team `json:"teams"`
	}{Users: []user{}, Teams: []team{}}
	for _, u := range us {
		if !u.Revoked {
			out.Users = append(out.Users, user{u.Name})
		}
	}
	for _, t := range ts {
		out.Teams = append(out.Teams, team{t.Name, t.Members})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (c *Console) handleSetMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Engagement string     `json:"engagement"`
		Operator   string     `json:"operator"`
		Team       string     `json:"team"`
		Role       authz.Role `json:"role"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if !c.canManage(w, r, req.Engagement, "set-member") {
		return
	}
	if ok, err := c.store.EngagementExists(r.Context(), req.Engagement); err != nil || !ok {
		httpx.Error(w, http.StatusBadRequest, "unknown engagement")
		return
	}
	var err error
	target := req.Operator
	if req.Team != "" {
		target = "@" + req.Team
		err = c.store.AttachTeam(r.Context(), req.Engagement, req.Team, req.Role)
	} else {
		if op, gerr := c.store.GetOperator(r.Context(), req.Operator); gerr != nil || op.Revoked {
			httpx.Error(w, http.StatusBadRequest, "operator must exist and be active")
			return
		}
		err = c.store.SetMember(r.Context(), req.Engagement, req.Operator, req.Role)
	}
	c.audit(r, "set-member", req.Engagement+" "+target+"="+string(req.Role), err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *Console) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eng, op, team := q.Get("engagement"), q.Get("operator"), q.Get("team")
	if !c.canManage(w, r, eng, "remove-member") {
		return
	}
	var err error
	target := op
	if team != "" {
		target = "@" + team
		err = c.store.DetachTeam(r.Context(), eng, team)
	} else {
		err = c.store.RemoveMember(r.Context(), eng, op)
	}
	c.audit(r, "remove-member", eng+" "+target, err == nil, errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	resp := map[string]string{"status": "ok"}
	if team == "" {
		if still, _ := c.store.Role(r.Context(), eng, op); still != "" {
			resp["note"] = op + " still has " + string(still) + " access through a team"
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

var _ = meta.ErrNotFound
