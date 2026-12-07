package e2e

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	"github.com/MateoV101/shadowsync-server/internal/server"
	"github.com/MateoV101/shadowsync-server/internal/storage"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func archiveContent(t *testing.T, c *client.Client, op string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for i := range 40 {
		p := fmt.Sprintf("operators/%s/scans/%02d-nmap-10.0.0.%d.md", op, i, i)
		files[p] = []byte(strings.Repeat(fmt.Sprintf("| 10.0.0.%d | 443/tcp | open | https | nginx 1.25 |\n", i), 80))
	}
	rnd := make([]byte, 20000)
	_, _ = rand.Read(rnd)
	files["operators/"+op+"/loot/blob.bin"] = rnd
	files["operators/"+op+"/loot/dup.bin"] = rnd
	for p, b := range files {
		_, err := c.Put(ctx, "acme", p, b, client.PutOptions{})
		must(t, err)
	}

	ow := "operators/" + op + "/scans/00-nmap-10.0.0.0.md"
	f, err := c.Get(ctx, "acme", ow)
	must(t, err)
	files[ow] = []byte("rescanned: all filtered\n")
	_, err = c.Put(ctx, "acme", ow, files[ow], client.PutOptions{IfMatch: f.ETag})
	must(t, err)
	gone := "operators/" + op + "/scans/01-nmap-10.0.0.1.md"
	f, err = c.Get(ctx, "acme", gone)
	must(t, err)
	must(t, c.Delete(ctx, "acme", gone, f.ETag))
	delete(files, gone)
	return files
}

func runJob(t *testing.T, c *client.Client, eng, kind string) client.Job {
	t.Helper()
	j, err := c.StartJob(ctx, eng, kind)
	must(t, err)
	j, err = c.WaitJob(ctx, j.ID, nil)
	must(t, err)
	return j
}

func engObjects(t *testing.T, h *Harness, eng string) (keys []string, total int64) {
	t.Helper()
	must(t, h.Blobs.List(ctx, eng+"/", func(o storage.Object) error {
		keys = append(keys, o.Key)
		total += o.Size
		return nil
	}))
	return
}

func engState(t *testing.T, h *Harness, eng string) string {
	t.Helper()
	st, err := h.Store.EngagementState(ctx, eng)
	must(t, err)
	return st.State
}

func checkZip(t *testing.T, data []byte, want map[string][]byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	must(t, err)
	got := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		must(t, err)
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = b
	}
	if _, ok := got[".shadowsync/manifest.json"]; !ok {
		t.Fatal("zip has no manifest")
	}
	delete(got, ".shadowsync/manifest.json")
	delete(got, ".shadowsync/broadcasts.jsonl")
	if len(got) != len(want) {
		t.Fatalf("zip has %d files, want %d", len(got), len(want))
	}
	for p, b := range want {
		if !bytes.Equal(got[p], b) {
			t.Fatalf("zip entry %s differs", p)
		}
	}
}

func TestArchiveRestoreExport(t *testing.T) {
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plaintext=%v", plain), func(t *testing.T) {
			h := Start(t, Options{Plaintext: plain})
			lead, ops := h.Engagement("acme", "alice")
			alice := ops["alice"]
			files := archiveContent(t, alice, "alice")
			_, before := engObjects(t, h, "acme")

			_, err := lead.StartJob(ctx, "acme", "archive")
			wantStatus(t, err, 403, "lead archive")

			j := runJob(t, h.Admin, "acme", "archive")
			if engState(t, h, "acme") != meta.StateArchived {
				t.Fatal("not archived")
			}
			keys, after := engObjects(t, h, "acme")
			if len(keys) != 1 || !strings.HasPrefix(keys[0], "acme/archive/") {
				t.Fatalf("objects left after archive: %v", keys)
			}
			if after*3 > before {
				t.Fatalf("archive %d bytes vs %d live: not much saved", after, before)
			}
			if int(j.Result["files"].(float64)) != len(files) {
				t.Fatalf("result: %v", j.Result)
			}

			_, err = alice.Get(ctx, "acme", "operators/alice/loot/blob.bin")
			wantStatus(t, err, 423, "get archived")
			_, err = alice.Put(ctx, "acme", "operators/alice/new.md", []byte("x"), client.PutOptions{})
			wantStatus(t, err, 423, "put archived")
			_, err = alice.Changes(ctx, "acme", 0, 10)
			wantStatus(t, err, 423, "changes archived")
			if !strings.Contains(err.Error(), "archived on") {
				t.Fatalf("423 message: %v", err)
			}

			_, err = h.Admin.StartJob(ctx, "acme", "archive")
			if err == nil {
				t.Fatal("re-archive accepted")
			}
			gcCount(t, h, 0)
			if keys, _ := engObjects(t, h, "acme"); len(keys) != 1 {
				t.Fatalf("gc touched the archive: %v", keys)
			}
			ms, _, err := h.Server.Metrics(ctx, true)
			must(t, err)
			for _, m := range ms {
				if m.ID == "acme" && (m.State != meta.StateArchived || m.ArchiveBytes == 0) {
					t.Fatalf("metrics: %+v", m)
				}
			}

			j = runJob(t, h.Admin, "acme", "export")
			var buf bytes.Buffer
			_, err = h.Admin.DownloadExport(ctx, j.ID, &buf)
			must(t, err)
			checkZip(t, buf.Bytes(), files)
			if _, err := h.Admin.DownloadExport(ctx, j.ID, io.Discard); err == nil {
				t.Fatal("export downloadable twice")
			}

			runJob(t, h.Admin, "acme", "restore")
			if engState(t, h, "acme") != meta.StateActive {
				t.Fatal("not active after restore")
			}
			for p, b := range files {
				f, err := alice.Get(ctx, "acme", p)
				must(t, err)
				if !bytes.Equal(f.Data, b) {
					t.Fatalf("%s differs after restore", p)
				}
			}
			_, err = alice.Put(ctx, "acme", "operators/alice/new.md", []byte("back"), client.PutOptions{})
			must(t, err)
			for _, k := range mustKeys(t, h) {
				if strings.Contains(k, "/archive/") {
					t.Fatalf("archive object kept after restore: %s", k)
				}
			}
			if rep := gcCount(t, h, 0); rep.Deleted != 0 {
				t.Fatalf("gc after restore deleted %d", rep.Deleted)
			}

			con := h.adminConsole()
			cj := con.want(202, "POST", "engagements/acme/archive", map[string]any{})
			consoleWait(t, con, cj["id"].(string))
			ej := con.want(202, "POST", "engagements/acme/export", map[string]any{})
			consoleWait(t, con, ej["id"].(string))
			code, out := con.do("GET", "exports/"+ej["id"].(string), nil, nil)
			if code != 200 {
				t.Fatalf("console export download: %d", code)
			}
			files["operators/alice/new.md"] = []byte("back")
			checkZip(t, []byte(out["_raw"].(string)), files)
			rj := con.want(202, "POST", "engagements/acme/restore", map[string]any{})
			consoleWait(t, con, rj["id"].(string))
			if engState(t, h, "acme") != meta.StateActive {
				t.Fatal("console restore")
			}
			if !strings.Contains(h.auditRows(t), "console-archive") {
				t.Fatal("console archive not audited")
			}
		})
	}
}

func mustKeys(t *testing.T, h *Harness) []string {
	t.Helper()
	k, _ := engObjects(t, h, "acme")
	return k
}

func consoleWait(t *testing.T, con *consoleClient, id string) map[string]any {
	t.Helper()
	for range 200 {
		j := con.want(200, "GET", "jobs/"+id, nil)
		switch j["state"] {
		case "done":
			return j
		case "failed":
			t.Fatalf("console job failed: %v", j["error"])
		}
		sleepMS(50)
	}
	t.Fatal("console job timed out")
	return nil
}

func TestArchiveFailuresLeaveEngagementIntact(t *testing.T) {
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plaintext=%v", plain), func(t *testing.T) {
			h := Start(t, Options{Plaintext: plain})
			_, ops := h.Engagement("acme", "alice")
			alice := ops["alice"]
			files := archiveContent(t, alice, "alice")
			keysBefore, _ := engObjects(t, h, "acme")

			intact := func(what string) {
				t.Helper()
				if s := engState(t, h, "acme"); s != meta.StateActive {
					t.Fatalf("%s: state %s", what, s)
				}
				keys, _ := engObjects(t, h, "acme")
				if keysBefore != nil && len(keys) != len(keysBefore) {
					t.Fatalf("%s: objects %d, want %d (%v)", what, len(keys), len(keysBefore), keys)
				}
				for p, b := range files {
					f, err := alice.Get(ctx, "acme", p)
					must(t, err)
					if !bytes.Equal(f.Data, b) {
						t.Fatalf("%s: %s differs", what, p)
					}
				}
			}
			failJob := func(what string) {
				t.Helper()
				j, err := h.Admin.StartJob(ctx, "acme", "archive")
				must(t, err)
				if _, err := h.Admin.WaitJob(ctx, j.ID, nil); err == nil {
					t.Fatalf("%s: archive succeeded", what)
				}
				intact(what)
			}

			putFail := func(k string) error {
				if strings.Contains(k, "/archive/") {
					return errors.New("injected archive put failure")
				}
				return nil
			}
			h.Blobs.PutHook.Store(&putFail)
			failJob("archive put")
			h.Blobs.PutHook.Store(nil)

			corrupt := func(k string, rc io.ReadCloser) io.ReadCloser {
				if !strings.Contains(k, "/archive/") {
					return rc
				}
				b, _ := io.ReadAll(rc)
				rc.Close()
				b[len(b)/2] ^= 0xff
				return io.NopCloser(bytes.NewReader(b))
			}
			h.Blobs.GetHook.Store(&corrupt)
			failJob("archive verify")
			h.Blobs.GetHook.Store(nil)

			h.Blobs.Fail.Store(true)
			j, err := h.Admin.StartJob(ctx, "acme", "archive")
			must(t, err)
			_, werr := h.Admin.WaitJob(ctx, j.ID, nil)
			h.Blobs.Fail.Store(false)
			if werr == nil {
				t.Fatal("archive with failing storage succeeded")
			}
			intact("storage down")
			_, err = alice.Put(ctx, "acme", "operators/alice/still-writable.md", []byte("ok"), client.PutOptions{})
			must(t, err)
			files["operators/alice/still-writable.md"] = []byte("ok")
			keysBefore, _ = engObjects(t, h, "acme")

			runJob(t, h.Admin, "acme", "archive")
			n := 0
			var nmu sync.Mutex
			blobFail := func(k string) error {
				nmu.Lock()
				defer nmu.Unlock()
				if !strings.Contains(k, "/archive/") {
					if n++; n == 5 {
						return errors.New("injected blob put failure")
					}
				}
				return nil
			}
			h.Blobs.PutHook.Store(&blobFail)
			j, err = h.Admin.StartJob(ctx, "acme", "restore")
			must(t, err)
			_, werr = h.Admin.WaitJob(ctx, j.ID, nil)
			h.Blobs.PutHook.Store(nil)
			if werr == nil {
				t.Fatal("restore with failing storage succeeded")
			}
			if s := engState(t, h, "acme"); s != meta.StateArchived {
				t.Fatalf("after failed restore: %s", s)
			}
			_, err = alice.Get(ctx, "acme", "operators/alice/loot/blob.bin")
			wantStatus(t, err, 423, "get after failed restore")
			runJob(t, h.Admin, "acme", "restore")
			keysBefore = nil
			intact("restore retry")
			keysBefore, _ = engObjects(t, h, "acme")

			runJob(t, h.Admin, "acme", "archive")
			keys, _ := engObjects(t, h, "acme")
			rc, err := h.Blobs.Backend.Get(ctx, keys[0])
			must(t, err)
			raw, _ := io.ReadAll(rc)
			rc.Close()
			raw[len(raw)/3] ^= 0x01
			must(t, h.Blobs.Backend.Put(ctx, keys[0], bytes.NewReader(raw), int64(len(raw))))
			j, err = h.Admin.StartJob(ctx, "acme", "restore")
			must(t, err)
			if _, err := h.Admin.WaitJob(ctx, j.ID, nil); err == nil {
				t.Fatal("restore of tampered archive succeeded")
			}
			if s := engState(t, h, "acme"); s != meta.StateArchived {
				t.Fatalf("after failed restore: %s", s)
			}
		})
	}
}

func TestArchiveCrashRecovery(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	files := archiveContent(t, ops["alice"], "alice")

	must(t, h.Store.SetEngagementState(ctx, "acme", meta.StateActive, meta.StateArchiving))
	tmpZip := filepath.Join(h.Dir.Tmp(), "ss-archive-123.zip")
	must(t, os.WriteFile(tmpZip, []byte("plaintext notes"), 0o600))
	stray := storage.ArchiveKey("acme", "20260101T000000Z")
	must(t, h.ServerBlobs.Put(ctx, stray, strings.NewReader("partial"), 7))
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 423, "put while archiving")
	must(t, h.Server.RecoverJobs(ctx))
	if engState(t, h, "acme") != meta.StateActive {
		t.Fatal("archiving not recovered")
	}
	if _, err := os.Stat(tmpZip); err == nil {
		t.Fatal("plaintext temp zip survived recovery")
	}
	for _, k := range mustKeys(t, h) {
		if strings.Contains(k, "/archive/") {
			t.Fatal("stray archive kept")
		}
	}

	runJob(t, h.Admin, "acme", "archive")
	leftover := "acme/e/ab/" + strings.Repeat("ab", 32)
	must(t, h.Blobs.Backend.Put(ctx, leftover, strings.NewReader("old"), 3))
	if rep := gcCount(t, h, 0); rep.Deleted != 1 {
		t.Fatalf("gc on archived engagement deleted %d, want 1", rep.Deleted)
	}

	must(t, h.Store.SetEngagementState(ctx, "acme", meta.StateArchived, meta.StateRestoring))
	if rep := gcCount(t, h, 0); rep.Deleted != 0 {
		t.Fatal("gc touched a restoring engagement")
	}
	must(t, h.Server.RecoverJobs(ctx))
	if engState(t, h, "acme") != meta.StateActive {
		t.Fatal("restoring not recovered")
	}
	for p, b := range files {
		f, err := ops["alice"].Get(ctx, "acme", p)
		must(t, err)
		if !bytes.Equal(f.Data, b) {
			t.Fatalf("%s differs after recovered restore", p)
		}
	}
}

func TestArchiveRacingWrites(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	archiveContent(t, alice, "alice")
	var mu sync.Mutex
	acked := map[string][]byte{}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				p := fmt.Sprintf("operators/alice/race/%d-%d.md", w, i)
				b := []byte(fmt.Sprintf("write %d %d", w, i))
				_, err := alice.Put(ctx, "acme", p, b, client.PutOptions{})
				switch client.StatusOf(err) {
				case 0:
					if err != nil {
						t.Errorf("put: %v", err)
						return
					}
					mu.Lock()
					acked[p] = b
					mu.Unlock()
				case 423:
				default:
					t.Errorf("put %s: %v", p, err)
					return
				}
			}
		}(w)
	}
	sleepMS(100)
	runJob(t, h.Admin, "acme", "archive")
	close(stop)
	wg.Wait()
	runJob(t, h.Admin, "acme", "restore")
	if len(acked) == 0 {
		t.Fatal("no writes landed before the archive")
	}
	for p, b := range acked {
		f, err := alice.Get(ctx, "acme", p)
		if err != nil || !bytes.Equal(f.Data, b) {
			t.Fatalf("acknowledged write %s lost: %v", p, err)
		}
	}
}

func TestConsoleExportOutlivesWriteTimeout(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{MaxFileSize: 16 << 20})
	_, ops := h.Engagement("acme", "alice")
	big := make([]byte, 6<<20)
	_, _ = rand.Read(big)
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/loot/big.bin", big, client.PutOptions{})
	must(t, err)

	cert, err := server.LoadServerCert(h.Dir)
	must(t, err)
	srv := &http.Server{Handler: h.Console.Handler(), WriteTimeout: 300 * time.Millisecond,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { srv.Close() })
	con := h.adminConsole()
	con.base, con.origin = "https://"+ln.Addr().String(), "https://"+ln.Addr().String()
	if code, _ := con.login("admin", newPW); code != 200 {
		t.Fatal("login on slow console")
	}
	j := con.want(202, "POST", "engagements/acme/export", map[string]any{})
	consoleWait(t, con, j["id"].(string))

	req, _ := http.NewRequest(http.MethodGet, con.base+"/console/api/exports/"+j["id"].(string), nil)
	resp, err := con.hc.Do(req)
	must(t, err)
	defer resp.Body.Close()
	var got bytes.Buffer
	buf := make([]byte, 64<<10)
	start := time.Now()
	for {
		n, err := resp.Body.Read(buf)
		got.Write(buf[:n])
		if err == io.EOF {
			break
		}
		must(t, err)
		time.Sleep(15 * time.Millisecond)
	}
	if time.Since(start) < time.Second {
		t.Skipf("download finished in %s; did not exceed the write timeout", time.Since(start))
	}
	checkZip(t, got.Bytes(), map[string][]byte{"operators/alice/loot/big.bin": big})
}

func TestArchivedMembersFrozen(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice")
	archiveContent(t, ops["alice"], "alice")
	con := h.adminConsole()
	con.want(201, "POST", "teams", map[string]string{"name": "red"})
	con.want(200, "POST", "members", map[string]string{"engagement": "acme", "team": "red", "role": "viewer"})
	runJob(t, h.Admin, "acme", "archive")

	wantStatus(t, lead.SetMember(ctx, "acme", "alice", "viewer"), 409, "lead set role")
	wantStatus(t, h.Admin.SetMember(ctx, "acme", "alice", "viewer"), 409, "admin set role")
	wantStatus(t, h.Admin.RemoveMember(ctx, "acme", "alice"), 409, "remove member")
	wantStatus(t, h.Admin.SetTeamRole(ctx, "acme", "red", "operator"), 409, "attach team")
	wantStatus(t, h.Admin.DetachTeam(ctx, "acme", "red"), 409, "detach team")
	code, out := con.do("POST", "members", map[string]string{"engagement": "acme", "operator": "alice", "role": "viewer"}, nil)
	if code != 409 || !strings.Contains(fmt.Sprint(out["error"]), "restore it") {
		t.Fatalf("console set member on archived: %d %v", code, out)
	}
	if role, _ := h.Store.Role(ctx, "acme", "alice"); role != "operator" {
		t.Fatalf("alice's role changed to %q while archived", role)
	}

	runJob(t, h.Admin, "acme", "restore")
	must(t, h.Admin.SetMember(ctx, "acme", "alice", "viewer"))
	must(t, h.Admin.DetachTeam(ctx, "acme", "red"))
}

func TestArchiveCancelledAtShutdown(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, _ := h.Engagement("acme")
	files := map[string][]byte{"shared/a.md": []byte("alpha"), "shared/b.md": []byte("bravo"), "shared/c.md": []byte("charlie")}
	for p, b := range files {
		_, err := lead.Put(ctx, "acme", p, b, client.PutOptions{})
		must(t, err)
	}
	inGet, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	hold := func(k string, rc io.ReadCloser) io.ReadCloser {
		if !strings.Contains(k, "/archive/") {
			once.Do(func() { close(inGet) })
			<-release
		}
		return rc
	}
	h.Blobs.GetHook.Store(&hold)
	j, err := h.Admin.StartJob(ctx, "acme", "archive")
	must(t, err)
	select {
	case <-inGet:
	case <-time.After(10 * time.Second):
		t.Fatal("archive never read a blob")
	}
	closed := make(chan struct{})
	go func() { h.Server.Close(); close(closed) }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not wait for the job to stop")
	}
	h.Blobs.GetHook.Store(nil)
	if st := engState(t, h, "acme"); st != meta.StateActive {
		t.Fatalf("engagement left %s", st)
	}
	got, err := h.Admin.GetJob(ctx, j.ID)
	must(t, err)
	if got.State != "failed" {
		t.Fatalf("job %+v", got)
	}
	for p, b := range files {
		f, err := lead.Get(ctx, "acme", p)
		if err != nil || !bytes.Equal(f.Data, b) {
			t.Fatalf("%s after the cancelled archive: %v", p, err)
		}
	}
	if _, err := h.Admin.StartJob(ctx, "acme", "archive"); err == nil {
		t.Fatal("a job started after Close")
	}
}
