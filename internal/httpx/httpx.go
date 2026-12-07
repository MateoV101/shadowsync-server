package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/MateoV101/shadowsync-server/internal/meta"
)

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func Error(w http.ResponseWriter, code int, msg string) {
	WriteJSON(w, code, map[string]string{"error": msg})
}

func ErrorCode(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg, "code": code})
}

func ReadJSON(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

const TooLargeMsg = "request too large"

var ErrTooLarge = errors.New(TooLargeMsg)

func ReadBoundedJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	if r.ContentLength > limit {
		return ErrTooLarge
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	err := ReadJSON(r, v, limit+1)
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		return ErrTooLarge
	}
	return err
}

func RemoteIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

type status struct {
	err  error
	code int
	msg  string
}

var statuses = []status{
	{meta.ErrLastAdmin, http.StatusConflict, ""},
	{meta.ErrPrecondition, http.StatusPreconditionFailed, ""},
	{meta.ErrCaseCollision, http.StatusConflict, ""},
	{meta.ErrNotFound, http.StatusNotFound, "not found"},
	{meta.ErrCursorExpired, http.StatusGone, ""},
	{meta.ErrFrozen, http.StatusLocked, "engagement is archived (or being archived): it is read-only"},
	{meta.ErrMembersFrozen, http.StatusConflict, ""},
	{meta.ErrNoSuchTeam, http.StatusNotFound, ""},
	{meta.ErrTeamRole, http.StatusBadRequest, ""},
	{meta.ErrSetupCode, http.StatusUnauthorized, ""},
	{meta.ErrSetupDone, http.StatusConflict, ""},
	{meta.ErrLastLead, http.StatusConflict, ""},
	{meta.ErrExists, http.StatusConflict, ""},
	{meta.ErrRevoked, http.StatusConflict, ""},
	{meta.ErrInvalidRequest, http.StatusBadRequest, ""},
	{meta.ErrBroadcastQuota, http.StatusTooManyRequests, ""},
	{meta.ErrNotMember, http.StatusBadRequest, ""},
}

func StatusFor(err error) (code int, msg string, ok bool) {
	for _, s := range statuses {
		if errors.Is(err, s.err) {
			if s.msg != "" {
				return s.code, s.msg, true
			}
			return s.code, err.Error(), true
		}
	}
	return http.StatusInternalServerError, InternalError, false
}

const InternalError = "internal error"
