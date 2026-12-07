package api

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pki"
	"github.com/MateoV101/shadowsync-server/internal/ratelimit"
)

const (
	CodeCertNotExpired    = "cert_not_expired"
	CodeRenewWindowPassed = "renew_window_passed"
	CodeDeviceRevoked     = "device_revoked"
	CodeCertReplaced      = "cert_replaced"
	CodeInvalidCert       = "invalid_cert"
)

const maxRenewExpiredBody = 64 << 10

type renewExpiredRequest struct {
	Cert string `json:"cert"`
	CSR  string `json:"csr"`
}

func (s *Server) handleRenewExpired(w http.ResponseWriter, r *http.Request) {
	ip := httpx.RemoteIP(r)
	deny := func(actor, dev, why string) { s.denyRenewExpired(r, actor, dev, why) }
	if !s.ipLimiter.Allow("renew-expired-ip:" + ratelimit.ClientKey(ip)) {
		s.auditRefused(r.Context(), ip, meta.AuditEntry{Action: "device.renew_expired"})
		httpx.ErrorCode(w, http.StatusTooManyRequests, CodeRateLimited, "too many renewal attempts; wait a minute and try again")
		return
	}
	var req renewExpiredRequest
	if err := httpx.ReadBoundedJSON(w, r, &req, maxRenewExpiredBody); err != nil {
		writeBodyError(w, err)
		return
	}

	old, err := pki.ParseCertPEM([]byte(req.Cert))
	var id pki.Identity
	if err == nil {
		id, err = s.ca.VerifyClientIgnoringExpiry(old)
	}
	if err != nil {
		deny("", "", "invalid certificate: "+err.Error())
		httpx.ErrorCode(w, http.StatusUnauthorized, CodeInvalidCert, "not a device certificate issued by this server")
		return
	}
	if !s.limiter.Allow("renew-expired:" + id.DeviceID) {
		s.auditRefused(r.Context(), ip, meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "device.renew_expired"})
		httpx.ErrorCode(w, http.StatusTooManyRequests, CodeRateLimited, "too many renewal attempts; wait a minute and try again")
		return
	}
	now := s.store.Now()
	if !now.After(old.NotAfter) {
		deny(id.Operator, id.DeviceID, "certificate not expired")
		httpx.ErrorCode(w, http.StatusConflict, CodeCertNotExpired, "certificate has not expired: renew it with /v1/renew")
		return
	}
	if grace := s.cfg.ExpiredRenewGrace; grace < 0 || now.Sub(old.NotAfter) >= grace {
		deny(id.Operator, id.DeviceID, "certificate expired "+old.NotAfter.UTC().Format(time.RFC3339)+", past the renewal window")
		httpx.ErrorCode(w, http.StatusUnauthorized, CodeRenewWindowPassed, "certificate expired too long ago to renew: enroll this device again")
		return
	}
	csr, err := parseCSR(req.CSR)
	if err != nil {
		deny(id.Operator, id.DeviceID, err.Error())
		httpx.ErrorCode(w, http.StatusBadRequest, CodeInvalidCSR, err.Error())
		return
	}
	if !samePublicKey(csr.PublicKey, old.PublicKey) {
		deny(id.Operator, id.DeviceID, "csr key differs from the certificate's")
		httpx.ErrorCode(w, http.StatusUnauthorized, CodeInvalidCSR, "renewal must use the device's current key")
		return
	}
	var certPEM []byte
	err = s.store.RenewDevice(r.Context(), id.Operator, id.DeviceID, id.Serial, func() (string, time.Time, error) {
		p, cert, err := s.ca.IssueClient([]byte(req.CSR), id.Operator, id.DeviceID, s.cfg.ClientTTL)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("%w: %w", meta.ErrInvalidRequest, err)
		}
		certPEM = p
		return cert.SerialNumber.Text(16), cert.NotAfter, nil
	})
	if err != nil {
		deny(id.Operator, id.DeviceID, err.Error())
		switch {
		case errors.Is(err, meta.ErrUnknownDevice):
			httpx.ErrorCode(w, http.StatusUnauthorized, CodeInvalidCert, "unknown device")
		case errors.Is(err, meta.ErrRevoked):
			httpx.ErrorCode(w, http.StatusUnauthorized, CodeDeviceRevoked, "this device or its user was revoked: ask an admin")
		case errors.Is(err, meta.ErrReplacedCert):
			httpx.ErrorCode(w, http.StatusUnauthorized, CodeCertReplaced, meta.ErrReplacedCert.Error())
		case errors.Is(err, meta.ErrInvalidRequest):
			httpx.ErrorCode(w, http.StatusBadRequest, CodeInvalidCSR, err.Error())
		default:
			s.writeStoreError(w, err)
		}
		return
	}
	s.audit(r.Context(), meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "device.renew_expired", Allowed: true,
		Reason: "certificate expired " + old.NotAfter.UTC().Format(time.RFC3339) + ", from " + ip})
	httpx.WriteJSON(w, http.StatusOK, certResponse{Cert: string(certPEM), CA: string(s.ca.CertPEM), Operator: id.Operator, Device: id.DeviceID})
}

func (s *Server) denyRenewExpired(r *http.Request, actor, dev, why string) {
	s.audit(r.Context(), meta.AuditEntry{Actor: actor, Device: dev, Action: "device.renew_expired",
		Reason: why + " from " + httpx.RemoteIP(r)})
}

func parseCSR(csrPEM string) (*x509.CertificateRequest, error) {
	blk, _ := pem.Decode([]byte(csrPEM))
	if blk == nil || blk.Type != "CERTIFICATE REQUEST" {
		return nil, errors.New("csr: no CERTIFICATE REQUEST PEM block")
	}
	csr, err := x509.ParseCertificateRequest(blk.Bytes)
	if err != nil {
		return nil, fmt.Errorf("csr: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, fmt.Errorf("csr signature: %w", err)
	}
	return csr, nil
}
