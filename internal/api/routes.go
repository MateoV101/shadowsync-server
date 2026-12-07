package api

import (
	"context"
	"net/http"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
)

type ctxKey int

const identityKey ctxKey = 0

func identity(r *http.Request) pki.Identity {
	id, ok := r.Context().Value(identityKey).(pki.Identity)
	if !ok {
		panic("api: request has no identity (handler not wrapped by authenticate)")
	}
	return id
}

func (s *Server) APIHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/me", s.handleMe)
	mux.HandleFunc("POST /v1/renew", s.handleRenew)
	mux.HandleFunc("GET /v1/versions", s.handleClientVersions)
	mux.HandleFunc("GET /v1/eng/{eng}/files/{path...}", s.handleGet)
	mux.HandleFunc("HEAD /v1/eng/{eng}/files/{path...}", s.handleGet)
	mux.HandleFunc("PUT /v1/eng/{eng}/files/{path...}", s.handlePut)
	mux.HandleFunc("DELETE /v1/eng/{eng}/files/{path...}", s.handleDelete)
	mux.HandleFunc("GET /v1/eng/{eng}/changes", s.handleChanges)
	mux.HandleFunc("GET /v1/eng/{eng}/snapshot", s.handleSnapshot)
	mux.HandleFunc("GET /v1/eng/{eng}/events", s.handleEvents)
	mux.HandleFunc("POST /v1/eng/{eng}/versions", s.handleVersions)
	mux.HandleFunc("POST /v1/eng/{eng}/access", s.handleAccess)
	mux.HandleFunc("GET /v1/eng/{eng}/members", s.handleMembers)
	mux.HandleFunc("POST /v1/eng/{eng}/broadcasts", s.handlePostBroadcast)
	mux.HandleFunc("GET /v1/eng/{eng}/broadcasts", s.handleListBroadcasts)
	mux.HandleFunc("POST /v1/admin/engagements", s.handleCreateEngagement)
	mux.HandleFunc("POST /v1/admin/members", s.handleSetMember)
	mux.HandleFunc("DELETE /v1/admin/members", s.handleRemoveMember)
	mux.HandleFunc("POST /v1/admin/revoke", s.handleRevoke)
	mux.HandleFunc("GET /v1/admin/engagements", s.handleListEngagements)
	mux.HandleFunc("GET /v1/admin/metrics", s.handleMetrics)
	mux.HandleFunc("GET /v1/admin/engagements/{eng}/members", s.handleEngagementMembers)
	mux.HandleFunc("GET /v1/admin/teams", s.handleListTeams)
	mux.HandleFunc("POST /v1/admin/teams", s.handleCreateTeam)
	mux.HandleFunc("DELETE /v1/admin/teams/{team}", s.handleDeleteTeam)
	mux.HandleFunc("POST /v1/admin/teams/{team}/members", s.handleAddTeamMember)
	mux.HandleFunc("DELETE /v1/admin/teams/{team}/members/{op}", s.handleRemoveTeamMember)
	mux.HandleFunc("POST /v1/admin/users", s.handleCreateUser)
	mux.HandleFunc("POST /v1/admin/engagements/{eng}/archive", s.handleStartJob("archive"))
	mux.HandleFunc("POST /v1/admin/engagements/{eng}/restore", s.handleStartJob("restore"))
	mux.HandleFunc("POST /v1/admin/engagements/{eng}/export", s.handleStartJob("export"))
	mux.HandleFunc("GET /v1/admin/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("GET /v1/admin/exports/{id}", s.handleDownloadExport)
	return s.authenticate(withGzip(mux))
}

func (s *Server) EnrollHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/login", s.handleKeyLogin)
	mux.HandleFunc("POST /v1/renew-expired", s.handleRenewExpired)
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	v := s.cfg.Version
	if v == "" {
		v = "dev"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": v})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			httpx.Error(w, http.StatusUnauthorized, "client certificate required")
			return
		}
		leaf := r.TLS.VerifiedChains[0][0]

		if time.Now().After(leaf.NotAfter) {
			httpx.Error(w, http.StatusUnauthorized, "client certificate expired")
			return
		}
		id, err := pki.IdentityOf(leaf)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, err.Error())
			return
		}
		if err := s.store.CheckIdentity(r.Context(), id.Operator, id.DeviceID, leaf.SerialNumber.Text(16)); err != nil {
			s.auditFirst(r.Context(), s.authRefusedRL, "auth@"+id.DeviceID+":"+err.Error(),
				err.Error()+" from "+httpx.RemoteIP(r)+"; further refusals of this device for the same reason in the next 15 minutes are not logged",
				meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "auth"})
			httpx.Error(w, http.StatusUnauthorized, err.Error())
			return
		}
		s.touchDevice(r.Context(), id.DeviceID, deviceClient(r))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey, id)))
	})
}
