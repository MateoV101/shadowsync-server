package api

import (
	"net/http"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
)

func (s *Server) isAdmin(r *http.Request) bool {
	op, err := s.store.GetOperator(r.Context(), identity(r).Operator)
	return err == nil && op.Admin
}

func (s *Server) isLeadOf(r *http.Request, eng string) bool {
	role, err := s.store.Role(r.Context(), eng, identity(r).Operator)
	return err == nil && role == authz.RoleLead
}

func (s *Server) adminAudit(r *http.Request, action, eng, detail string, ok bool) {
	id := identity(r)
	s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: action, Eng: eng, Path: detail, Allowed: ok})
}

func (s *Server) handleCreateEngagement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Lead string `json:"lead,omitempty"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	me := identity(r).Operator
	if req.Lead != "" && req.Lead != me {
		s.adminAudit(r, "create-engagement", req.ID, req.Lead, false)
		httpx.Error(w, http.StatusBadRequest, "the creator is the owner; hand it over afterwards with ss eng user add <user> --role owner")
		return
	}
	if err := s.store.CreateOwnedEngagement(r.Context(), req.ID, me); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "create-engagement", req.ID, me, true)
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": req.ID, "owner": me})
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Operator string `json:"operator"`
		Device   string `json:"device,omitempty"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	id := identity(r)

	self := req.Operator == id.Operator && req.Device != ""
	if !s.isAdmin(r) && !self {
		s.adminAudit(r, "revoke", "", req.Operator+"/"+req.Device, false)
		httpx.Error(w, http.StatusForbidden, "admin only")
		return
	}
	var err error
	switch {
	case req.Device != "":
		err = s.store.RevokeDevice(r.Context(), req.Operator, req.Device)
	case req.Operator == id.Operator:
		httpx.Error(w, http.StatusBadRequest, "you can't revoke yourself; ask another admin")
		return
	default:

		err = s.store.RevokeUser(r.Context(), req.Operator)
	}
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.adminAudit(r, "revoke", "", req.Operator+"/"+req.Device, true)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}
