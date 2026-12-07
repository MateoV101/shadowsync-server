package api

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"time"

	"crypto/rand"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/ratelimit"
)

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	op, err := s.store.GetOperator(r.Context(), id.Operator)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	ms, err := s.store.Memberships(r.Context(), id.Operator)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	if ms == nil {
		ms = []meta.Membership{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"operator": id.Operator, "device": id.DeviceID, "admin": op.Admin,
		"cert_not_after": id.NotAfter, "memberships": ms, "versions": s.versionsBrief(r),
	})
}

type csrRequest struct {
	CSR string `json:"csr"`
}

type certResponse struct {
	Cert     string `json:"cert"`
	CA       string `json:"ca"`
	Operator string `json:"operator"`
	Device   string `json:"device"`

	Credential string `json:"credential,omitempty"`
}

func (s *Server) handleRenew(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	if !s.limiter.Allow("renew:" + id.DeviceID) {
		httpx.Error(w, http.StatusTooManyRequests, "too many renewals; try again later")
		return
	}
	var req csrRequest
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if !sameKey(req.CSR, r.TLS.VerifiedChains[0][0]) {
		httpx.Error(w, http.StatusBadRequest, "renewal must use the device's current key")
		return
	}
	certPEM, cert, err := s.ca.IssueClient([]byte(req.CSR), id.Operator, id.DeviceID, s.cfg.ClientTTL)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.RecordRenewal(r.Context(), id.DeviceID, cert.SerialNumber.Text(16), cert.NotAfter); err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "renew", Allowed: true})
	httpx.WriteJSON(w, http.StatusOK, certResponse{Cert: string(certPEM), CA: string(s.ca.CertPEM), Operator: id.Operator, Device: id.DeviceID})
}

func sameKey(csrPEM string, leaf *x509.Certificate) bool {
	blk, _ := pem.Decode([]byte(csrPEM))
	if blk == nil {
		return false
	}
	csr, err := x509.ParseCertificateRequest(blk.Bytes)
	if err != nil {
		return false
	}
	return samePublicKey(csr.PublicKey, leaf.PublicKey)
}

func samePublicKey(a, b any) bool {
	da, err1 := x509.MarshalPKIXPublicKey(a)
	db, err2 := x509.MarshalPKIXPublicKey(b)
	return err1 == nil && err2 == nil && bytes.Equal(da, db)
}

func newDeviceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type keyLoginRequest struct {
	Key    string `json:"key"`
	CSR    string `json:"csr"`
	Device string `json:"device,omitempty"`
}

const (
	CodeEnrollInvalid = "enroll_code_invalid"
	CodeEnrollExpired = "enroll_code_expired"
	CodeEnrollUsed    = "enroll_code_used"
	CodeEnrollRevoked = "enroll_code_revoked"
	CodeRateLimited   = "rate_limited"
	CodeInvalidCSR    = "invalid_csr"
	CodeBadRequest    = "invalid_request"
	CodeNotDeviceCode = "device_code_required"
	CodeTooLarge      = "request_too_large"
)

const maxLoginBody = 16 << 10

var errEnrollRateLimited = errors.New("too many login attempts; wait a minute and try again")

var enrollErrors = []struct {
	err  error
	code string
}{
	{meta.ErrCodeInvalid, CodeEnrollInvalid},
	{meta.ErrCodeExpired, CodeEnrollExpired},
	{meta.ErrCodeUsed, CodeEnrollUsed},
	{meta.ErrCodeRevoked, CodeEnrollRevoked},
}

func (s *Server) handleKeyLogin(w http.ResponseWriter, r *http.Request) {
	var req keyLoginRequest
	if err := httpx.ReadBoundedJSON(w, r, &req, maxLoginBody); err != nil {
		writeBodyError(w, err)
		return
	}
	if meta.IsEnrollCode(req.Key) {
		s.redeemEnrollCode(w, r, req)
		return
	}
	s.refuseAPIKey(w, r)
}

func (s *Server) redeemEnrollCode(w http.ResponseWriter, r *http.Request, req keyLoginRequest) {
	ip := httpx.RemoteIP(r)
	id, secret, _, perr := meta.ParseEnrollCode(req.Key)
	src := ratelimit.ClientKey(ip)
	limKey := "code-ip:" + src
	if perr == nil {
		limKey = "code:" + id + "@" + src
	}
	if !s.ipLimiter.Allow("login-ip:"+src) || !s.limiter.Allow(limKey) {
		s.auditRefused(r.Context(), ip, meta.AuditEntry{Action: "enroll_code.redeem", Path: id})
		httpx.ErrorCode(w, http.StatusTooManyRequests, CodeRateLimited, errEnrollRateLimited.Error())
		return
	}
	if perr != nil {
		s.audit(r.Context(), meta.AuditEntry{Action: "enroll_code.redeem", Reason: "malformed code from " + ip})
		httpx.ErrorCode(w, http.StatusUnauthorized, CodeEnrollInvalid, meta.ErrCodeInvalid.Error())
		return
	}
	var certPEM []byte
	gate := func(user string) error {
		if s.userLimiter.Blocked("user:" + user) {
			return errEnrollRateLimited
		}
		return nil
	}
	code, dev, err := s.store.RedeemEnrollCode(r.Context(), id, secret, gate, newDeviceID,
		func(user, deviceID string) (string, time.Time, error) {
			p, cert, err := s.ca.IssueClient([]byte(req.CSR), user, deviceID, s.cfg.ClientTTL)
			if err != nil {
				return "", time.Time{}, fmt.Errorf("%w: %w", meta.ErrInvalidRequest, err)
			}
			certPEM = p
			return cert.SerialNumber.Text(16), cert.NotAfter, nil
		})
	audit := meta.AuditEntry{Actor: code.User, Device: dev, Action: "enroll_code.redeem", Path: id, Allowed: err == nil}
	switch {
	case errors.Is(err, errEnrollRateLimited):
		s.auditRefused(r.Context(), ip, audit)
	case err == nil:
		audit.Reason = "new device " + dev
		if code.DeviceName != "" {
			audit.Reason += " (" + code.DeviceName + ")"
		}
		audit.Reason += " from " + ip
		s.audit(r.Context(), audit)
	default:
		audit.Reason = err.Error() + " from " + ip
		s.audit(r.Context(), audit)
	}
	if err == nil {
		httpx.WriteJSON(w, http.StatusOK, certResponse{Cert: string(certPEM), CA: string(s.ca.CertPEM), Operator: code.User, Device: dev,
			Credential: "enroll_code"})
		return
	}

	if code.User != "" && !errors.Is(err, errEnrollRateLimited) && !errors.Is(err, meta.ErrInvalidRequest) {
		s.userLimiter.Record("user:" + code.User)
	}
	switch {
	case errors.Is(err, errEnrollRateLimited):
		httpx.ErrorCode(w, http.StatusTooManyRequests, CodeRateLimited, err.Error())
		return
	case errors.Is(err, meta.ErrInvalidRequest):

		httpx.ErrorCode(w, http.StatusBadRequest, CodeInvalidCSR, err.Error())
		return
	}
	for _, e := range enrollErrors {
		if errors.Is(err, e.err) {
			httpx.ErrorCode(w, http.StatusUnauthorized, e.code, e.err.Error())
			return
		}
	}
	s.writeStoreError(w, err)
}

func writeBodyError(w http.ResponseWriter, err error) {
	if errors.Is(err, httpx.ErrTooLarge) {
		httpx.ErrorCode(w, http.StatusRequestEntityTooLarge, CodeTooLarge, httpx.TooLargeMsg)
		return
	}
	httpx.ErrorCode(w, http.StatusBadRequest, CodeBadRequest, "invalid JSON")
}

func (s *Server) auditRefused(ctx context.Context, ip string, e meta.AuditEntry) {
	s.auditFirst(ctx, s.refusedRL, e.Action+"@"+ratelimit.ClientKey(ip),
		"rate limited from "+ip+"; further refusals from this address in the next minute are not logged", e)
}

func (s *Server) auditFirst(ctx context.Context, rl *ratelimit.Limiter, key, reason string, e meta.AuditEntry) {
	if !rl.Allow(key) {
		return
	}
	e.Allowed = false
	e.Reason = reason
	s.audit(ctx, e)
}

func (s *Server) refuseAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.ipLimiter.Allow("login-ip:" + ratelimit.ClientKey(httpx.RemoteIP(r))) {
		httpx.ErrorCode(w, http.StatusTooManyRequests, CodeRateLimited, "too many login attempts")
		return
	}
	s.audit(r.Context(), meta.AuditEntry{Action: "auth", Allowed: false, Reason: "not a device code, from " + httpx.RemoteIP(r)})
	httpx.ErrorCode(w, http.StatusUnauthorized, CodeNotDeviceCode,
		"this server only accepts device codes (ssc_...): ask your admin for one, or create it in the console under Devices, then run ss login again")
}

func (s *Server) GCEnrollCodes(ctx context.Context) error {
	exp, purged, err := s.store.GCEnrollCodes(ctx, meta.EnrollCodeRetention)
	if err != nil {
		return err
	}
	if exp > 0 || purged > 0 {
		s.log.Info("enrollment code gc", "expired", exp, "purged", purged)
	}
	return nil
}

func (s *Server) KeyPin() string { return pki.Fingerprint(s.ca.Cert) }
