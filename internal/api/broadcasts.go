package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
)

const BroadcastRate = 10

func (s *Server) handlePostBroadcast(w http.ResponseWriter, r *http.Request) {
	eng, role, ok := s.engRole(w, r)
	if !ok {
		return
	}
	id := identity(r)
	if role == authz.RoleViewer {
		s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "broadcast", Eng: eng, Reason: "viewers can't post broadcasts"})
		httpx.Error(w, http.StatusForbidden, "viewers can't post broadcasts")
		return
	}
	var req struct {
		Kind     string `json:"kind"`
		Severity string `json:"severity"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		Path     string `json:"path"`
		Agent    string `json:"agent"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON (fields: kind, severity, title, body, path, agent)")
		return
	}

	b, err := meta.NormalizeBroadcast(meta.Broadcast{Operator: id.Operator, Device: id.DeviceID, Agent: req.Agent,
		Kind: req.Kind, Severity: req.Severity, Title: req.Title, Body: req.Body, Path: req.Path})
	if err != nil {
		s.writeStoreError(w, err)
		return
	}

	if !s.bcastLimiter.Allow(id.Operator + "/" + eng) {
		httpx.Error(w, http.StatusTooManyRequests, "too many broadcasts: at most "+strconv.Itoa(BroadcastRate)+" per minute per engagement")
		return
	}
	b, err = s.store.AddBroadcast(r.Context(), eng, b)
	if errors.Is(err, meta.ErrBroadcastQuota) {

		s.writeStoreError(w, err)
		return
	}
	if err != nil {
		s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "broadcast", Eng: eng, Reason: err.Error()})
		s.writeStoreError(w, err)
		return
	}

	s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "broadcast", Eng: eng,
		Path: strconv.FormatInt(b.ID, 10), Reason: b.Kind + "/" + b.Severity, Allowed: true})
	s.hub.publish(eng, hubEvent{kind: eventBroadcast, id: b.ID})
	httpx.WriteJSON(w, http.StatusCreated, b)
}

func (s *Server) handleListBroadcasts(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	after, limit, err := httpx.BroadcastQuery(r)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	bs, latest, err := s.store.ListBroadcasts(r.Context(), eng, after, limit)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, meta.BroadcastList{Broadcasts: bs, Latest: latest})
}
