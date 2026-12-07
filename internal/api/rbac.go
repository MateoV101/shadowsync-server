package api

import (
	"errors"
	"net/http"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
	"github.com/MateoV101/shadowsync-server/internal/secret"
)

func (s *Server) canManageEng(r *http.Request, eng string) bool {
	return s.isAdmin(r) || s.isLeadOf(r, eng)
}

func (s *Server) deny(w http.ResponseWriter, r *http.Request, action, eng, detail, msg string) {
	s.adminAudit(r, action, eng, detail, false)
	httpx.Error(w, http.StatusForbidden, msg)
}

func (s *Server) handleSetMember(w http.ResponseWriter, r *http.Request) {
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
	target := req.Operator
	if req.Team != "" {
		target = "@" + req.Team
	}
	if !s.canManageEng(r, req.Engagement) {
		s.deny(w, r, "set-member", req.Engagement, target, "admin or engagement lead only")
		return
	}
	if ok, err := s.store.EngagementExists(r.Context(), req.Engagement); err != nil || !ok {
		httpx.Error(w, http.StatusNotFound, "no such engagement")
		return
	}
	var err error
	switch {
	case req.Team != "" && req.Operator != "":
		httpx.Error(w, http.StatusBadRequest, "give operator or team, not both")
		return
	case req.Team != "":
		err = s.store.AttachTeam(r.Context(), req.Engagement, req.Team, req.Role)
	default:
		op, gerr := s.store.GetOperator(r.Context(), req.Operator)
		if gerr != nil {
			httpx.Error(w, http.StatusNotFound, "unknown operator (only admins create users: ss user create)")
			return
		}
		if op.Revoked {
			httpx.Error(w, http.StatusBadRequest, "operator is revoked")
			return
		}
		err = s.store.SetMember(r.Context(), req.Engagement, req.Operator, req.Role)
	}
	if err != nil {
		s.adminAudit(r, "set-member", req.Engagement, target, false)
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "set-member", req.Engagement, target+"="+string(req.Role), true)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eng, op, team := q.Get("engagement"), q.Get("operator"), q.Get("team")
	target := op
	if team != "" {
		target = "@" + team
	}
	if !s.canManageEng(r, eng) {
		s.deny(w, r, "remove-member", eng, target, "admin or engagement lead only")
		return
	}
	var err error
	if team != "" {
		err = s.store.DetachTeam(r.Context(), eng, team)
	} else {
		err = s.store.RemoveMember(r.Context(), eng, op)
	}
	if err != nil {
		s.adminAudit(r, "remove-member", eng, target, false)
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "remove-member", eng, target, true)
	resp := map[string]string{"status": "ok"}
	if team == "" {
		if still, _ := s.store.Role(r.Context(), eng, op); still != "" {
			resp["note"] = op + " still has " + string(still) + " access through a team"
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

type EngagementSummary struct {
	ID      string     `json:"id"`
	Role    authz.Role `json:"role,omitempty"`
	State   string     `json:"state"`
	Members int        `json:"members"`
}

func (s *Server) handleListEngagements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := identity(r).Operator
	all, err := s.store.ListEngagements(ctx)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	admin := s.isAdmin(r)
	out := []EngagementSummary{}
	for _, e := range all {
		role := e.Members[me]
		if !admin && role == "" {
			continue
		}
		st, _ := s.store.EngagementState(ctx, e.ID)
		out = append(out, EngagementSummary{ID: e.ID, Role: authz.Role(role), State: st.State, Members: len(e.Members)})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) handleEngagementMembers(w http.ResponseWriter, r *http.Request) {
	eng := r.PathValue("eng")
	ctx := r.Context()
	role, _ := s.store.Role(ctx, eng, identity(r).Operator)
	if role == "" && !s.isAdmin(r) {
		httpx.Error(w, http.StatusForbidden, "not a member of this engagement")
		return
	}
	members, err := s.store.Members(ctx, eng)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	grants, err := s.store.Grants(ctx, eng)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	teams := map[string]authz.Role{}
	if ts, err := s.store.ListTeams(ctx); err == nil {
		for _, t := range ts {
			if r, ok := t.Engagements[eng]; ok {
				teams[t.Name] = r
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"members": members, "grants": grants, "teams": teams})
}

func (s *Server) adminOnly(w http.ResponseWriter, r *http.Request, action, detail string) bool {
	if s.isAdmin(r) {
		return true
	}
	s.deny(w, r, action, "", detail, "admin only")
	return false
}

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r, "list-teams", "") {
		return
	}
	ts, err := s.store.ListTeams(r.Context())
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ts)
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !s.adminOnly(w, r, "create-team", req.Name) {
		return
	}
	if err := s.store.CreateTeam(r.Context(), req.Name, identity(r).Operator); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "create-team", "", req.Name, true)
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"name": req.Name})
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	team := r.PathValue("team")
	if !s.adminOnly(w, r, "delete-team", team) {
		return
	}
	if err := s.store.DeleteTeam(r.Context(), team); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "delete-team", "", team, true)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAddTeamMember(w http.ResponseWriter, r *http.Request) {
	team := r.PathValue("team")
	var req struct {
		Operator string `json:"operator"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !s.adminOnly(w, r, "team-add", team+"/"+req.Operator) {
		return
	}
	op, err := s.store.GetOperator(r.Context(), req.Operator)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "unknown operator")
		return
	}
	if op.Revoked {
		httpx.Error(w, http.StatusBadRequest, "operator is revoked")
		return
	}
	if err := s.store.AddTeamMember(r.Context(), team, req.Operator); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "team-add", "", team+"/"+req.Operator, true)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRemoveTeamMember(w http.ResponseWriter, r *http.Request) {
	team, op := r.PathValue("team"), r.PathValue("op")
	if !s.adminOnly(w, r, "team-remove", team+"/"+op) {
		return
	}
	if err := s.store.RemoveTeamMember(r.Context(), team, op); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "team-remove", "", team+"/"+op, true)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Operator string `json:"operator"`
		Admin    bool   `json:"admin"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if !s.adminOnly(w, r, "create-user", req.Operator) {
		return
	}
	if !pathnorm.ValidOperator(req.Operator) {
		httpx.Error(w, http.StatusBadRequest, "invalid user name")
		return
	}
	pw := secret.RandomPassword()
	hash, err := secret.HashPassword(pw, s.cfg.BcryptCost)
	if err == nil {
		err = s.store.CreateUser(r.Context(), req.Operator, hash, req.Admin)
	}
	if err != nil {
		if errors.Is(err, meta.ErrExists) {
			httpx.Error(w, http.StatusConflict, "user already exists (reset their password in the console instead)")
			return
		}
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "create-user", "", req.Operator, true)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"operator": req.Operator, "admin": req.Admin, "temporary_password": pw})
}
