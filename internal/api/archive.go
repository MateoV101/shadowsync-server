package api

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/storage"
)

const manifestName = ".shadowsync/manifest.json"

const broadcastsName = ".shadowsync/broadcasts.jsonl"

type manifestEntry struct {
	Path  string `json:"path"`
	SHA   string `json:"sha256"`
	Size  int64  `json:"size"`
	Owner string `json:"owner"`
	Seq   int64  `json:"seq"`
}

type manifest struct {
	Engagement string          `json:"engagement"`
	Created    time.Time       `json:"created"`
	Files      []manifestEntry `json:"files"`

	Broadcasts int `json:"broadcasts,omitempty"`
}

type Job struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Eng      string         `json:"engagement"`
	Actor    string         `json:"actor"`
	State    string         `json:"state"`
	Progress string         `json:"progress"`
	Error    string         `json:"error,omitempty"`
	Result   map[string]any `json:"result,omitempty"`
	Started  time.Time      `json:"started"`
	Ended    time.Time      `json:"ended,omitzero"`
	file     string
}

type jobs struct {
	mu   sync.Mutex
	byID map[string]*Job
	busy map[string]string
}

func (s *Server) jobState() *jobs {
	s.jobsOnce.Do(func() { s.jobsMu = &jobs{byID: map[string]*Job{}, busy: map[string]string{}} })
	return s.jobsMu
}

var (
	ErrJobRunning = errors.New("another archive/restore/export job is running for this engagement")
	ErrWrongState = errors.New("wrong engagement state")

	ErrShuttingDown = errors.New("server is shutting down")
)

func (s *Server) StartJob(ctx context.Context, kind, eng, actor string) (Job, error) {
	if kind != "archive" && kind != "restore" && kind != "export" {
		return Job{}, fmt.Errorf("%w: unknown job %q", meta.ErrInvalidRequest, kind)
	}
	st, err := s.store.EngagementState(ctx, eng)
	if err != nil {
		return Job{}, err
	}
	need := map[string][]string{"archive": {meta.StateActive}, "restore": {meta.StateArchived},
		"export": {meta.StateActive, meta.StateArchived}}[kind]
	if !slices.Contains(need, st.State) {
		return Job{}, fmt.Errorf("%w: %s is %s; %s needs it %s", ErrWrongState, eng, st.State, kind, strings.Join(need, " or "))
	}
	js := s.jobState()
	js.mu.Lock()
	if s.ctx.Err() != nil {
		js.mu.Unlock()
		return Job{}, ErrShuttingDown
	}
	if id, ok := js.busy[eng]; ok {
		js.mu.Unlock()
		return Job{}, fmt.Errorf("%w (%s)", ErrJobRunning, id)
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	j := &Job{ID: hex.EncodeToString(b), Kind: kind, Eng: eng, Actor: actor, State: "running", Started: time.Now().UTC()}
	js.byID[j.ID] = j
	js.busy[eng] = j.ID
	s.jobWG.Add(1)
	js.mu.Unlock()
	s.audit(ctx, meta.AuditEntry{Actor: actor, Action: kind + "-start", Eng: eng, Allowed: true, Reason: "job " + j.ID})
	go func() {
		defer s.jobWG.Done()
		s.runJob(s.ctx, j)
	}()
	return s.snapshotJob(j), nil
}

func (s *Server) snapshotJob(j *Job) Job {
	js := s.jobState()
	js.mu.Lock()
	defer js.mu.Unlock()
	c := *j
	return c
}

func (s *Server) GetJob(id string) (Job, bool) {
	js := s.jobState()
	js.mu.Lock()
	defer js.mu.Unlock()
	j, ok := js.byID[id]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

func (s *Server) progress(j *Job, f string, a ...any) {
	js := s.jobState()
	js.mu.Lock()
	j.Progress = fmt.Sprintf(f, a...)
	js.mu.Unlock()
}

func (s *Server) runJob(ctx context.Context, j *Job) {
	var res map[string]any
	var err error
	switch j.Kind {
	case "archive":
		res, err = s.archive(ctx, j)
	case "restore":
		res, err = s.restore(ctx, j)
	case "export":
		res, err = s.export(ctx, j)
	}
	js := s.jobState()
	js.mu.Lock()
	j.Ended, j.Result = time.Now().UTC(), res
	if err != nil {
		j.State, j.Error = "failed", err.Error()
	} else {
		j.State = "done"
	}
	delete(js.busy, j.Eng)
	js.mu.Unlock()
	reason := "ok"
	if err != nil {
		reason = err.Error()
		s.log.Error("job failed", "kind", j.Kind, "eng", j.Eng, "err", err)
	}
	s.audit(ctx, meta.AuditEntry{Actor: j.Actor, Action: j.Kind, Eng: j.Eng, Allowed: err == nil, Reason: reason})
	if j.Kind == "export" && j.file != "" {

		file := j.file
		time.AfterFunc(time.Hour, func() { _ = os.Remove(file) })
	}
}

func (s *Server) buildZip(ctx context.Context, j *Job, eng string) (string, manifest, error) {
	files, _, err := s.store.Snapshot(ctx, eng)
	if err != nil {
		return "", manifest{}, err
	}
	f, err := os.CreateTemp(s.cfg.TempDir, "ss-archive-*.zip")
	if err != nil {
		return "", manifest{}, err
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(f.Name())
		}
	}()
	zw := zip.NewWriter(f)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestCompression) })
	m := manifest{Engagement: eng, Created: time.Now().UTC()}
	for i, fm := range files {
		if err := ctx.Err(); err != nil {
			return "", m, err
		}
		if i%50 == 0 {
			s.progress(j, "packing %d/%d files", i, len(files))
		}
		fm, rc, err := s.openCurrent(ctx, eng, fm)
		if errors.Is(err, meta.ErrNotFound) {
			continue
		}
		if err != nil {
			return "", m, fmt.Errorf("reading %s: %w", fm.Path, err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: fm.Path, Method: zip.Deflate, Modified: fm.Updated})
		if err != nil {
			rc.Close()
			return "", m, err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(w, h), rc)
		rc.Close()
		if err != nil {
			return "", m, fmt.Errorf("reading %s: %w", fm.Path, err)
		}
		if sum := hex.EncodeToString(h.Sum(nil)); sum != fm.ETag || n != fm.Size {
			return "", m, fmt.Errorf("%s: stored content doesn't match its hash; not archiving", fm.Path)
		}
		m.Files = append(m.Files, manifestEntry{Path: fm.Path, SHA: fm.ETag, Size: fm.Size, Owner: fm.Owner, Seq: fm.Seq})
	}
	if m.Broadcasts, err = writeBroadcasts(ctx, s.store, zw, eng); err != nil {
		return "", m, err
	}
	mw, err := zw.Create(manifestName)
	if err != nil {
		return "", m, err
	}
	if err := json.NewEncoder(mw).Encode(m); err != nil {
		return "", m, err
	}
	if err := zw.Close(); err != nil {
		return "", m, err
	}
	if err := f.Sync(); err != nil {
		return "", m, err
	}
	ok = true
	return f.Name(), m, nil
}

func writeBroadcasts(ctx context.Context, store *meta.Store, zw *zip.Writer, eng string) (int, error) {
	var enc *json.Encoder
	n := 0
	for after := int64(0); ; {
		page, _, err := store.ListBroadcasts(ctx, eng, after, meta.BroadcastListMax)
		if err != nil {
			return 0, err
		}
		if len(page) > 0 && enc == nil {
			w, err := zw.CreateHeader(&zip.FileHeader{Name: broadcastsName, Method: zip.Deflate, Modified: time.Now().UTC()})
			if err != nil {
				return 0, err
			}
			enc = json.NewEncoder(w)
		}
		for i := range page {
			if err := enc.Encode(&page[i]); err != nil {
				return 0, err
			}
		}
		n += len(page)
		if len(page) < meta.BroadcastListMax {
			return n, nil
		}
		after = page[len(page)-1].ID
	}
}

func (s *Server) fetchObject(ctx context.Context, key string) (string, error) {
	rc, err := s.blobs.Get(ctx, key)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	f, err := os.CreateTemp(s.cfg.TempDir, "ss-fetch-*.zip")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), f.Close()
}

func verifyZip(path string, expected map[string]string) (manifest, error) {
	var m manifest
	zr, err := zip.OpenReader(path)
	if err != nil {
		return m, fmt.Errorf("archive unreadable: %w", err)
	}
	defer zr.Close()
	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	mf, ok := entries[manifestName]
	if !ok {
		return m, errors.New("archive has no manifest")
	}
	rc, err := mf.Open()
	if err == nil {
		err = json.NewDecoder(rc).Decode(&m)
		rc.Close()
	}
	if err != nil {
		return m, fmt.Errorf("archive manifest: %w", err)
	}
	if len(m.Files) != len(expected) {
		return m, fmt.Errorf("archive holds %d files, expected %d", len(m.Files), len(expected))
	}
	for _, e := range m.Files {
		if expected[e.Path] != e.SHA {
			return m, fmt.Errorf("archive entry %s doesn't match the engagement's records", e.Path)
		}
		f, ok := entries[e.Path]
		if !ok {
			return m, fmt.Errorf("archive lacks %s", e.Path)
		}
		if err := checkEntry(f, e.SHA); err != nil {
			return m, fmt.Errorf("archive entry %s is corrupt", e.Path)
		}
	}
	return m, nil
}

func checkEntry(f *zip.File, sha string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	h := sha256.New()

	if _, err := io.Copy(h, rc); err != nil { //nolint:gosec // G110: see above
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sha {
		return errors.New("hash mismatch")
	}
	return nil
}

func (s *Server) liveHashes(ctx context.Context, eng string) (map[string]string, int64, error) {
	files, _, err := s.store.Snapshot(ctx, eng)
	if err != nil {
		return nil, 0, err
	}
	out := make(map[string]string, len(files))
	seen := map[string]bool{}
	var stored int64
	for _, f := range files {
		out[f.Path] = f.ETag
		if !seen[f.ETag] {
			seen[f.ETag] = true
			stored += s.storedSize(f.Size)
		}
	}
	return out, stored, nil
}

func (s *Server) archive(ctx context.Context, j *Job) (map[string]any, error) {
	eng := j.Eng

	s.blobMu.Lock()
	err := s.store.SetEngagementState(ctx, eng, meta.StateActive, meta.StateArchiving)
	s.blobMu.Unlock()
	if err != nil {
		return nil, err
	}
	key := storage.ArchiveKey(eng, time.Now().UTC().Format("20060102T150405Z"))
	uploaded := false
	fail := func(err error) (map[string]any, error) {

		bg := context.WithoutCancel(ctx)
		if uploaded {
			_ = storage.DeletePhysical(bg, s.blobs, key)
		}
		if rerr := s.store.SetEngagementState(bg, eng, meta.StateArchiving, meta.StateActive); rerr != nil {
			s.log.Error("archive rollback", "eng", eng, "err", rerr)
		}
		return nil, err
	}
	expected, liveStored, err := s.liveHashes(ctx, eng)
	if err != nil {
		return fail(err)
	}
	zipPath, m, err := s.buildZip(ctx, j, eng)
	if err != nil {
		return fail(err)
	}
	defer os.Remove(zipPath)
	fi, err := os.Stat(zipPath)
	if err != nil {
		return fail(err)
	}
	s.progress(j, "storing archive (%d bytes)", fi.Size())
	zf, err := os.Open(zipPath)
	if err != nil {
		return fail(err)
	}
	err = s.blobs.Put(ctx, key, zf, fi.Size())
	zf.Close()
	if err != nil {
		return fail(fmt.Errorf("storing archive: %w", err))
	}
	uploaded = true

	s.progress(j, "verifying stored archive")
	back, err := s.fetchObject(ctx, key)
	if err != nil {
		return fail(fmt.Errorf("re-reading archive: %w", err))
	}
	defer os.Remove(back)
	if _, err := verifyZip(back, expected); err != nil {
		return fail(err)
	}
	stored := s.storedSize(fi.Size())
	if err := s.store.MarkArchived(ctx, eng, key, stored, liveStored, int64(len(m.Files))); err != nil {
		return fail(err)
	}

	s.progress(j, "freeing blobs")
	freed, n, err := s.purgeBlobs(ctx, eng)
	if err != nil {

		s.log.Error("archive purge incomplete", "eng", eng, "err", err)
	}
	_, _ = s.ScanStorage(ctx, eng)
	return map[string]any{"files": len(m.Files), "archive_bytes": stored, "freed_bytes": freed, "freed_blobs": n,
		"live_stored_bytes": liveStored}, nil
}

func (s *Server) purgeBlobs(ctx context.Context, eng string) (int64, int, error) {
	lister, ok := s.blobs.(storage.Lister)
	if !ok {
		return 0, 0, errors.New("storage backend can't list objects")
	}
	var doomed []storage.Object
	if err := lister.List(ctx, eng+"/", func(o storage.Object) error {
		if blobName.MatchString(o.Key) {
			doomed = append(doomed, o)
		}
		return nil
	}); err != nil {
		return 0, 0, err
	}
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	if st, err := s.store.EngagementState(ctx, eng); err != nil || st.State != meta.StateArchived {
		return 0, 0, fmt.Errorf("refusing to purge %s: not archived", eng)
	}
	var freed int64
	for i, o := range doomed {
		if err := ctx.Err(); err != nil {
			return freed, i, err
		}
		if err := storage.DeletePhysical(ctx, s.blobs, o.Key); err != nil {
			return freed, i, err
		}
		freed += o.Size
	}
	return freed, len(doomed), nil
}

func (s *Server) restore(ctx context.Context, j *Job) (map[string]any, error) {
	eng := j.Eng

	s.blobMu.Lock()
	err := s.store.SetEngagementState(ctx, eng, meta.StateArchived, meta.StateRestoring)
	s.blobMu.Unlock()
	if err != nil {
		return nil, err
	}
	res, err := s.restoreFromArchive(ctx, j, eng)
	if err != nil {

		if rerr := s.store.SetEngagementState(context.WithoutCancel(ctx), eng, meta.StateRestoring, meta.StateArchived); rerr != nil {
			s.log.Error("restore rollback", "eng", eng, "err", rerr)
		}
	}
	return res, err
}

func (s *Server) restoreFromArchive(ctx context.Context, j *Job, eng string) (map[string]any, error) {
	st, err := s.store.EngagementState(ctx, eng)
	if err != nil {
		return nil, err
	}
	if st.ArchiveKey == "" {
		return nil, errors.New("no archive recorded for " + eng)
	}
	expected, _, err := s.liveHashes(ctx, eng)
	if err != nil {
		return nil, err
	}
	s.progress(j, "downloading archive")
	local, err := s.fetchObject(ctx, st.ArchiveKey)
	if err != nil {
		return nil, fmt.Errorf("reading archive: %w", err)
	}
	defer os.Remove(local)
	s.progress(j, "verifying archive")
	m, err := verifyZip(local, expected)
	if err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(local)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	byName := map[string]*zip.File{}
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	done := map[string]bool{}
	for i, e := range m.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if i%50 == 0 {
			s.progress(j, "restoring %d/%d files", i, len(m.Files))
		}
		if done[e.SHA] {
			continue
		}
		key, err := storage.BlobKey(eng, e.SHA)
		if err != nil {
			return nil, err
		}
		if ok, err := s.blobs.Exists(ctx, key); err != nil {
			return nil, err
		} else if !ok {
			rc, err := byName[e.Path].Open()
			if err != nil {
				return nil, err
			}
			err = s.blobs.Put(ctx, key, rc, e.Size)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("restoring %s: %w", e.Path, err)
			}
		}
		done[e.SHA] = true
	}

	for p, sha := range expected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, _ := storage.BlobKey(eng, sha)
		rc, err := s.blobs.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("verifying %s: %w", p, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, rc)
		rc.Close()
		if err != nil || hex.EncodeToString(h.Sum(nil)) != sha {
			return nil, fmt.Errorf("restored %s doesn't verify", p)
		}
	}
	if err := s.store.MarkRestored(ctx, eng); err != nil {
		return nil, err
	}
	_ = storage.DeletePhysical(ctx, s.blobs, st.ArchiveKey)
	_, _ = s.ScanStorage(ctx, eng)
	return map[string]any{"files": len(m.Files), "blobs": len(done)}, nil
}

func (s *Server) export(ctx context.Context, j *Job) (map[string]any, error) {
	st, err := s.store.EngagementState(ctx, j.Eng)
	if err != nil {
		return nil, err
	}
	var path string
	if st.State == meta.StateArchived {
		s.progress(j, "decrypting stored archive")
		path, err = s.fetchObject(ctx, st.ArchiveKey)
	} else {
		path, _, err = s.buildZip(ctx, j, j.Eng)
	}
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	js := s.jobState()
	js.mu.Lock()
	j.file = path
	js.mu.Unlock()
	return map[string]any{"bytes": fi.Size(), "filename": j.Eng + "-" + time.Now().UTC().Format("20060102") + ".zip"}, nil
}

func (s *Server) ServeExport(w http.ResponseWriter, _ *http.Request, id string) {
	j, ok := s.GetJob(id)
	if !ok || j.Kind != "export" || j.State != "done" || j.file == "" {
		httpx.Error(w, http.StatusNotFound, "no finished export with that id")
		return
	}
	f, err := os.Open(j.file)
	if err != nil {
		httpx.Error(w, http.StatusGone, "export expired; run it again")
		return
	}
	defer f.Close()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	name, _ := j.Result["filename"].(string)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.Copy(w, f); err == nil {
		f.Close()
		_ = os.Remove(j.file)
	}
}

func (s *Server) RecoverJobs(ctx context.Context) error {

	for _, pat := range []string{"ss-archive-*.zip", "ss-fetch-*.zip", "ss-upload-*"} {
		left, _ := filepath.Glob(filepath.Join(s.cfg.TempDir, pat))
		for _, f := range left {
			_ = os.Remove(f)
		}
	}
	arch, err := s.store.EngagementsInState(ctx, meta.StateArchiving)
	if err != nil {
		return err
	}
	for _, eng := range arch {
		if lister, ok := s.blobs.(storage.Lister); ok {
			_ = lister.List(ctx, eng+"/archive/", func(o storage.Object) error {
				return storage.DeletePhysical(ctx, s.blobs, o.Key)
			})
		}
		if err := s.store.SetEngagementState(ctx, eng, meta.StateArchiving, meta.StateActive); err != nil {
			return err
		}
		s.log.Warn("recovered interrupted archive", "eng", eng)
	}
	rest, err := s.store.EngagementsInState(ctx, meta.StateRestoring)
	if err != nil {
		return err
	}
	for _, eng := range rest {
		j := &Job{ID: "recovery", Kind: "restore", Eng: eng}
		if _, err := s.restoreFromArchive(ctx, j, eng); err != nil {
			s.log.Error("recovering interrupted restore", "eng", eng, "err", err)
			_ = s.store.SetEngagementState(ctx, eng, meta.StateRestoring, meta.StateArchived)
			continue
		}
		s.log.Warn("completed interrupted restore", "eng", eng)
	}
	return nil
}

func (s *Server) handleStartJob(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eng := r.PathValue("eng")
		if !s.adminOnly(w, r, kind, eng) {
			return
		}
		j, err := s.StartJob(r.Context(), kind, eng, identity(r).Operator)
		if err != nil {
			s.writeStoreError(w, err)
			return
		}
		s.adminAudit(r, kind, eng, "job "+j.ID, true)
		httpx.WriteJSON(w, http.StatusAccepted, j)
	}
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r, "job", "") {
		return
	}
	j, ok := s.GetJob(r.PathValue("id"))
	if !ok {
		httpx.Error(w, http.StatusNotFound, "no such job")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, j)
}

func (s *Server) handleDownloadExport(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r, "export-download", "") {
		return
	}
	s.ServeExport(w, r, r.PathValue("id"))
}

func (s *Server) StartJobAny(ctx context.Context, kind, eng, actor string) (any, error) {
	return s.StartJob(ctx, kind, eng, actor)
}

func (s *Server) GetJobAny(id string) (any, bool) { return s.GetJob(id) }
