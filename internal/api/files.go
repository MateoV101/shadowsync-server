package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	eng, role, ok := s.engRole(w, r)
	if !ok {
		return
	}
	path, ok := s.cleanPath(w, r)
	if !ok {
		return
	}
	id := identity(r)
	if d := authz.Decide(authz.Request{Actor: id.Operator, Role: role, Op: authz.Read, Path: path}); !d.Allow {
		httpx.Error(w, http.StatusForbidden, d.Reason)
		return
	}
	f, err := s.store.GetFile(r.Context(), eng, path)
	if err != nil || f.Deleted {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	var rc io.ReadCloser
	if r.Method != http.MethodHead {
		f, rc, err = s.openCurrent(r.Context(), eng, f)
		if errors.Is(err, meta.ErrNotFound) {
			httpx.Error(w, http.StatusNotFound, "not found")
			return
		}
		if err != nil {
			s.log.Error("blob read", "eng", eng, "etag", f.ETag, "err", err)
			httpx.Error(w, http.StatusBadGateway, "storage unavailable")
			return
		}
		defer rc.Close()
	}
	if inm := r.Header.Get("If-None-Match"); inm != "" && unquoteETag(inm) == f.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", quoteETag(f.ETag))
	w.Header().Set("X-Owner", f.Owner)
	w.Header().Set("X-Seq", strconv.FormatInt(f.Seq, 10))
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, rc); err != nil {

		s.log.Error("blob read", "eng", eng, "path", path, "err", err)
		if gw, ok := w.(*gzipWriter); ok {
			gw.abort()
		}
		panic(http.ErrAbortHandler)
	}
}

func (s *Server) openCurrent(ctx context.Context, eng string, f meta.FileMeta) (meta.FileMeta, io.ReadCloser, error) {
	key, err := storage.BlobKey(eng, f.ETag)
	if err != nil {
		return f, nil, err
	}
	rc, err := s.blobs.Get(ctx, key)
	if !errors.Is(err, storage.ErrNotFound) {
		return f, rc, err
	}
	g, gerr := s.store.GetFile(ctx, eng, f.Path)
	switch {
	case errors.Is(gerr, meta.ErrNotFound) || (gerr == nil && g.Deleted):
		return f, nil, meta.ErrNotFound
	case gerr != nil:
		return f, nil, gerr
	case g.ETag == f.ETag:
		return f, nil, err
	}
	key, _ = storage.BlobKey(eng, g.ETag)
	rc, err = s.blobs.Get(ctx, key)
	return g, rc, err
}

func preconditionFrom(r *http.Request) meta.Precondition {
	var p meta.Precondition
	if v := r.Header.Get("If-Match"); v != "" {
		p.IfMatch = unquoteETag(v)
	}
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == "*" {
		p.IfNoneMatch = true
	}
	return p
}

func (s *Server) handlePut(w http.ResponseWriter, r *http.Request) {
	eng, role, ok := s.engRole(w, r)
	if !ok {
		return
	}
	path, ok := s.cleanPath(w, r)
	if !ok {
		return
	}
	id := identity(r)
	ctx := r.Context()
	audit := meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "put", Eng: eng, Path: path}
	auth := s.authorizer(id, role, authz.Create, path)

	if cur, err := s.store.GetFile(ctx, eng, path); err == nil {
		err = auth(&cur)
		if err != nil {
			audit.Reason = err.Error()
			s.audit(ctx, audit)
			s.writeStoreError(w, err)
			return
		}
	} else if errors.Is(err, meta.ErrNotFound) {
		if err := auth(nil); err != nil {
			audit.Reason = err.Error()
			s.audit(ctx, audit)
			s.writeStoreError(w, err)
			return
		}
	} else {
		s.writeStoreError(w, err)
		return
	}

	if r.ContentLength > s.cfg.MaxFileSize {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	tmp, err := os.CreateTemp(s.cfg.TempDir, "ss-upload-*")
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	body, gzipped, ok := requestBody(w, r)
	if !ok {
		return
	}
	h := sha256.New()

	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, s.cfg.MaxFileSize+1))
	if err != nil {
		if gzipped {
			httpx.Error(w, http.StatusBadRequest, "invalid or interrupted gzip body")
		} else {
			httpx.Error(w, http.StatusBadRequest, "upload interrupted")
		}
		return
	}
	if n > s.cfg.MaxFileSize {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "file too large")
		return
	}
	if !gzipped && r.ContentLength >= 0 && n != r.ContentLength {
		httpx.Error(w, http.StatusBadRequest, "body shorter than Content-Length")
		return
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if want := r.Header.Get("X-Content-SHA256"); want != "" && !strings.EqualFold(want, sum) {
		httpx.Error(w, http.StatusBadRequest, "content hash mismatch")
		return
	}
	if !s.withinQuota(ctx, w, id.Operator, n) {
		return
	}
	s.blobMu.RLock()
	defer s.blobMu.RUnlock()
	if !s.storeBlob(ctx, w, eng, sum, tmp, n) {
		return
	}

	res, err := s.store.Put(ctx, eng, path, id.Operator, sum, n, preconditionFrom(r), auth)
	audit.Allowed = err == nil
	if err != nil {
		audit.Reason = err.Error()
	}
	s.audit(ctx, audit)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.hub.publish(eng, hubEvent{kind: eventSeq})
	s.reapReplaced(eng, res.PrevETag, sum)
	w.Header().Set("ETag", quoteETag(sum))
	w.Header().Set("X-Seq", strconv.FormatInt(res.Seq, 10))
	code := http.StatusOK
	if res.Created {
		code = http.StatusCreated
	}
	httpx.WriteJSON(w, code, map[string]any{"etag": sum, "seq": res.Seq, "owner": res.Owner, "size": n})
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	eng, role, ok := s.engRole(w, r)
	if !ok {
		return
	}
	path, ok := s.cleanPath(w, r)
	if !ok {
		return
	}
	id := identity(r)
	res, err := s.store.Delete(r.Context(), eng, path, id.Operator, preconditionFrom(r), s.authorizer(id, role, authz.Delete, path))
	audit := meta.AuditEntry{Actor: id.Operator, Device: id.DeviceID, Action: "delete", Eng: eng, Path: path, Allowed: err == nil}
	if err != nil {
		audit.Reason = err.Error()
	}
	s.audit(r.Context(), audit)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	s.hub.publish(eng, hubEvent{kind: eventSeq})
	s.reap(eng, res.PrevETag)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"seq": res.Seq})
}

func (s *Server) handleChanges(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ch, next, more, err := s.store.Changes(r.Context(), eng, since, limit)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	if ch == nil {
		ch = []meta.Change{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"changes": ch, "next": next, "more": more})
}

func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	v, err := s.store.Versions(r.Context(), eng, req.Paths)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"versions": v})
}

func (s *Server) handleAccess(w http.ResponseWriter, r *http.Request) {
	eng, role, ok := s.engRole(w, r)
	if !ok {
		return
	}
	var req struct {
		Checks []struct {
			Path string `json:"path"`
			Op   string `json:"op"`
		} `json:"checks"`
	}
	if err := httpx.ReadJSON(r, &req, maxJSONBody); err != nil || len(req.Checks) > 1000 {
		httpx.Error(w, http.StatusBadRequest, "invalid JSON or more than 1000 checks")
		return
	}
	type result struct {
		Allow   bool   `json:"allow"`
		Ignored bool   `json:"ignored,omitempty"`
		Reason  string `json:"reason,omitempty"`
	}
	id := identity(r)
	out := make([]result, len(req.Checks))
	for i, c := range req.Checks {
		path, err := pathnorm.Clean(c.Path)
		if err != nil {
			out[i] = result{Reason: err.Error()}
			continue
		}
		if pathnorm.Ignored(path) {
			out[i] = result{Ignored: true, Reason: "local-only path is never synced"}
			continue
		}
		op := authz.Create
		switch c.Op {
		case "write":
		case "delete":
			op = authz.Delete
		default:
			out[i] = result{Reason: "op must be write or delete"}
			continue
		}
		var cur *meta.FileMeta
		if f, err := s.store.GetFile(r.Context(), eng, path); err == nil {
			cur = &f
		} else if !errors.Is(err, meta.ErrNotFound) {
			s.writeStoreError(w, err)
			return
		}
		if err := s.authorizer(id, role, op, path)(cur); err != nil {
			out[i] = result{Reason: err.Error()}
			continue
		}
		out[i] = result{Allow: true}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"results": out})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	files, head, err := s.store.Snapshot(r.Context(), eng)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	if files == nil {
		files = []meta.FileMeta{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"files": files, "seq": head})
}

func (s *Server) handleMembers(w http.ResponseWriter, r *http.Request) {
	eng, _, ok := s.engRole(w, r)
	if !ok {
		return
	}
	m, err := s.store.Members(r.Context(), eng)
	if err != nil {
		s.writeStoreError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (s *Server) withinQuota(ctx context.Context, w http.ResponseWriter, op string, n int64) bool {
	lim := s.cfg.MaxUserStorage
	if lim <= 0 {
		return true
	}
	used, err := s.store.UserBytes(ctx, op)
	if err != nil {
		s.writeStoreError(w, err)
		return false
	}
	if used+n > lim {
		httpx.Error(w, http.StatusInsufficientStorage, fmt.Sprintf("storage quota reached: %s already stores %d MiB of %d MiB; delete files or ask an admin", op, used>>20, lim>>20))
		return false
	}
	return true
}

func (s *Server) storeBlob(ctx context.Context, w http.ResponseWriter, eng, sum string, tmp *os.File, n int64) bool {
	key, _ := storage.BlobKey(eng, sum)
	exists, err := s.blobs.Exists(ctx, key)
	if err != nil {
		s.log.Error("blob stat", "err", err)
		httpx.Error(w, http.StatusBadGateway, "storage unavailable")
		return false
	}
	if exists {
		return true
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		s.writeStoreError(w, err)
		return false
	}
	if err := s.blobs.Put(ctx, key, tmp, n); err != nil {
		s.log.Error("blob write", "err", err)
		httpx.Error(w, http.StatusBadGateway, "storage unavailable")
		return false
	}
	return true
}
