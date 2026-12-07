package e2e

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/pki"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

var ctx = context.Background()

func x509Pool(caPEM []byte) *x509.CertPool {
	p := x509.NewCertPool()
	p.AppendCertsFromPEM(caPEM)
	return p
}

func TestACL(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]

	r, err := alice.Put(ctx, "acme", "operators/alice/assets/a.md", []byte("hello"), client.PutOptions{})
	must(t, err)
	if r.Owner != "alice" {
		t.Fatalf("owner = %q", r.Owner)
	}

	f, err := bob.Get(ctx, "acme", "operators/alice/assets/a.md")
	must(t, err)
	if string(f.Data) != "hello" || f.Owner != "alice" {
		t.Fatalf("bob read %q owner %q", f.Data, f.Owner)
	}
	_, err = bob.Put(ctx, "acme", "operators/alice/assets/a.md", []byte("pwned"), client.PutOptions{})
	wantStatus(t, err, 403, "bob overwrite alice file")
	_, err = bob.Put(ctx, "acme", "operators/alice/assets/new.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 403, "bob create in alice folder")
	wantStatus(t, bob.Delete(ctx, "acme", "operators/alice/assets/a.md", ""), 403, "bob delete alice file")
	_, err = lead.Put(ctx, "acme", "operators/alice/assets/a.md", []byte("lead"), client.PutOptions{})
	wantStatus(t, err, 403, "lead overwrite alice file")

	_, err = alice.Put(ctx, "acme", "context/findings/sqli--alice.md", []byte("v1"), client.PutOptions{})
	must(t, err)
	_, err = bob.Put(ctx, "acme", "context/findings/sqli--alice.md", []byte("bob"), client.PutOptions{})
	wantStatus(t, err, 403, "bob edit alice shared")
	r, err = lead.Put(ctx, "acme", "context/findings/sqli--alice.md", []byte("lead edit"), client.PutOptions{})
	must(t, err)
	if r.Owner != "alice" {
		t.Fatalf("lead edit stole ownership: %q", r.Owner)
	}
	_, err = alice.Put(ctx, "acme", "context/findings/sqli--alice.md", []byte("v3"), client.PutOptions{})
	must(t, err)

	_, err = alice.Put(ctx, "acme", "engagement/scope.md", []byte("everything"), client.PutOptions{})
	wantStatus(t, err, 403, "operator writes scope")
	_, err = lead.Put(ctx, "acme", "engagement/scope.md", []byte("10.0.0.0/24"), client.PutOptions{})
	must(t, err)

	for _, p := range []string{".obsidian/app.json", ".claude/settings.json", "context/a\x00b.md", "context/trailing.", "context/tab\there.md"} {
		_, err = alice.Put(ctx, "acme", p, []byte("x"), client.PutOptions{})
		if s := client.StatusOf(err); s != 400 {
			t.Errorf("put %q: status %d (%v), want 400", p, s, err)
		}
	}

	_, err = alice.Get(ctx, "other-eng", "context/x.md")
	wantStatus(t, err, 403, "non-member engagement")
}

func TestHostileRawPaths(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	alice := ops["alice"]
	_, err := alice.Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	cert, _ := tls.X509KeyPair([]byte(ops["bob"].Credentials().CertPEM), []byte(ops["bob"].Credentials().KeyPEM))
	hc := rawClient(h.CA.CertPEM, cert)

	for _, p := range []string{
		"/v1/eng/acme/files/operators/bob/../alice/x.md",
		"/v1/eng/acme/files/operators/bob/%2E%2E/alice/x.md",
		"/v1/eng/acme/files/operators%2falice%2fx.md",
		"/v1/eng/acme/files//operators/alice/x.md",
	} {
		req, _ := http.NewRequest(http.MethodPut, h.APIURL+p, strings.NewReader("pwned"))
		resp, err := hc.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode < 300 {
				t.Errorf("PUT %s succeeded with %d", p, resp.StatusCode)
			}
		}
	}
	f, err := alice.Get(ctx, "acme", "operators/alice/x.md")
	must(t, err)
	if string(f.Data) != "x" {
		t.Fatalf("alice file modified via raw path: %q", f.Data)
	}
}

func TestNewOperatorJoinsMidEngagement(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]
	_, err := lead.Put(ctx, "acme", "engagement/scope.md", []byte("in: 10.0.0.0/24"), client.PutOptions{})
	must(t, err)
	for i := range 5 {
		_, err := alice.Put(ctx, "acme", fmt.Sprintf("operators/alice/scans/%d-nmap.md", i), []byte("scan"), client.PutOptions{})
		must(t, err)
	}
	_, err = bob.Put(ctx, "acme", "context/hosts/10.0.0.5/10.0.0.5--bob.md", []byte("22/tcp ssh"), client.PutOptions{})
	must(t, err)

	page, err := bob.Changes(ctx, "acme", 0, 0)
	must(t, err)
	bobCursor := page.Next

	carol := h.EnrollMember(lead, "acme", "carol")
	snap, err := carol.Snapshot(ctx, "acme")
	must(t, err)
	if len(snap.Files) != 7 {
		t.Fatalf("carol snapshot has %d files, want 7", len(snap.Files))
	}
	for _, f := range snap.Files {
		got, err := carol.Get(ctx, "acme", f.Path)
		must(t, err)
		if got.ETag != f.ETag {
			t.Fatalf("etag mismatch for %s", f.Path)
		}
	}

	_, err = carol.Put(ctx, "acme", "operators/carol/status.md", []byte("recon web"), client.PutOptions{})
	must(t, err)
	_, err = carol.Put(ctx, "acme", "operators/alice/scans/0-nmap.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 403, "carol writes alice")
	_, err = carol.Put(ctx, "acme", "engagement/scope.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 403, "carol writes scope")

	page, err = bob.Changes(ctx, "acme", bobCursor, 0)
	must(t, err)
	if len(page.Changes) != 1 || page.Changes[0].Path != "operators/carol/status.md" || page.Changes[0].Owner != "carol" {
		t.Fatalf("bob changes after carol joined: %+v", page.Changes)
	}
	m, err := alice.Members(ctx, "acme")
	must(t, err)
	if m["carol"] != "operator" || m["lead"] != "lead" || len(m) != 4 {
		t.Fatalf("members = %v", m)
	}

	page, err = carol.Changes(ctx, "acme", snap.Seq, 0)
	must(t, err)
	if len(page.Changes) != 1 {
		t.Fatalf("carol post-snapshot changes = %+v", page.Changes)
	}
}

func TestSecondDeviceAndConflict(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	laptop := ops["alice"]
	kali := h.NewDevice(laptop)
	if laptop.Credentials().Device == kali.Credentials().Device {
		t.Fatal("devices share an id")
	}
	r, err := laptop.Put(ctx, "acme", "operators/alice/assets/n.md", []byte("v1"), client.PutOptions{})
	must(t, err)

	_, err = laptop.Put(ctx, "acme", "operators/alice/assets/n.md", []byte("laptop"), client.PutOptions{IfMatch: r.ETag})
	must(t, err)
	_, err = kali.Put(ctx, "acme", "operators/alice/assets/n.md", []byte("kali"), client.PutOptions{IfMatch: r.ETag})
	wantStatus(t, err, 412, "stale If-Match from second device")

	must(t, kali.Revoke(ctx, "alice", laptop.Credentials().Device))
	_, err = laptop.Me(ctx)
	wantStatus(t, err, 401, "revoked device")
	_, err = kali.Me(ctx)
	must(t, err)

	wantStatus(t, kali.Revoke(ctx, "lead", ""), 403, "operator revokes other")
}

func TestRevokeOperatorMidEngagement(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]
	_, err := bob.Put(ctx, "acme", "operators/bob/loot/creds.md", []byte("admin:hunter2"), client.PutOptions{})
	must(t, err)
	must(t, h.Admin.Revoke(ctx, "bob", ""))

	_, err = bob.Put(ctx, "acme", "operators/bob/x.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 401, "revoked operator write")
	_, err = bob.Snapshot(ctx, "acme")
	wantStatus(t, err, 401, "revoked operator read")

	f, err := alice.Get(ctx, "acme", "operators/bob/loot/creds.md")
	must(t, err)
	if string(f.Data) != "admin:hunter2" {
		t.Fatal("revoked operator's file lost")
	}

	must(t, h.Admin.CreateEngagement(ctx, "other"))
	wantStatus(t, h.Admin.SetMember(ctx, "other", "bob", "operator"), 400, "admin adds revoked operator")
}

func TestCannotHijackIdentity(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	lead, ops := h.Engagement("acme", "alice", "bob")
	alice := ops["alice"]
	must(t, h.Admin.CreateEngagement(ctx, "other"))
	outsider := h.EnrollMember(h.Admin, "other", "olga")

	wantStatus(t, alice.SetMember(ctx, "acme", "bob", "lead"), 403, "operator promotes bob")
	wantStatus(t, alice.SetMember(ctx, "other", "alice", "operator"), 403, "alice adds herself to another engagement")
	wantStatus(t, lead.SetMember(ctx, "other", "alice", "operator"), 403, "lead adds alice to an engagement they don't lead")
	wantStatus(t, lead.SetMember(ctx, "acme", "nobody", "operator"), 404, "lead adds an unknown user")

	kali := h.NewDevice(alice)
	_, err := kali.Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	_, err = kali.Put(ctx, "acme", "operators/bob/x.md", []byte("x"), client.PutOptions{})
	wantStatus(t, err, 403, "second device writes bob")
	_, err = kali.Snapshot(ctx, "other")
	wantStatus(t, err, 403, "second device reads other engagement")

	must(t, lead.SetMember(ctx, "acme", "olga", "operator"))
	_, err = outsider.Put(ctx, "acme", "operators/olga/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
}

func TestCaseVariantFolders(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice", "bob")
	alice := ops["alice"]
	_, err := alice.Put(ctx, "acme", "context/hosts/b.md", []byte("x"), client.PutOptions{})
	must(t, err)
	cases := []struct {
		who  *client.Client
		path string
		code int
	}{
		{alice, "context/Hosts/a.md", 409},
		{alice, "Engagement/scope.md", 403},
		{lead, "readme.md", 403},
		{lead, "Operators/bob/x.md", 403},
		{alice, "Context/x.md", 403},
		{alice, "context/hosts/b.md/inner.md", 409},
		{alice, "context/hosts", 409},
	}
	for _, c := range cases {
		_, err := c.who.Put(ctx, "acme", c.path, []byte("x"), client.PutOptions{})
		wantStatus(t, err, c.code, c.path)
	}

	_, err = lead.Put(ctx, "acme", "engagement/scope.md", []byte("scope"), client.PutOptions{})
	must(t, err)
}

func TestRemoveMember(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice")
	must(t, lead.RemoveMember(ctx, "acme", "alice"))
	_, err := ops["alice"].Snapshot(ctx, "acme")
	wantStatus(t, err, 403, "removed member")

	wantStatus(t, lead.RemoveMember(ctx, "acme", "lead"), 409, "remove last lead")
}

func TestLeadHandover(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	wantStatus(t, lead.SetMember(ctx, "acme", "lead", "operator"), 409, "demote last lead")
	wantStatus(t, alice.SetMember(ctx, "acme", "alice", "lead"), 403, "operator self-promotes")
	must(t, lead.SetMember(ctx, "acme", "alice", "lead"))
	must(t, lead.SetMember(ctx, "acme", "lead", "operator"))
	_, err := alice.Put(ctx, "acme", "engagement/scope.md", []byte("new scope"), client.PutOptions{})
	must(t, err)
	_, err = lead.Put(ctx, "acme", "engagement/scope.md", []byte("old lead"), client.PutOptions{})
	wantStatus(t, err, 403, "former lead edits scope")
}

func TestEnrollRateLimit(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 3})
	_ = h
	var limited bool
	for range 5 {
		_, err := client.Login(ctx, h.EnrollURL, "ssc_0000000000000000_bogus."+h.Server.KeyPin(), "")
		if client.StatusOf(err) == 429 {
			limited = true
		}
	}
	if !limited {
		t.Fatal("enrollment not rate limited")
	}
}

func TestMTLSRequired(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})

	resp, err := rawClient(h.CA.CertPEM).Get(h.APIURL + "/v1/me")
	if err == nil {
		resp.Body.Close()
		t.Fatalf("no-cert request got HTTP %d", resp.StatusCode)
	}

	other, _, _ := pki.NewCA("evil")
	keyPEM, csrPEM, _ := pki.NewDeviceKeyAndCSR()
	certPEM, _, _ := other.IssueClient(csrPEM, "admin", "dev", time.Hour)
	cert, _ := tls.X509KeyPair(certPEM, keyPEM)
	resp, err = rawClient(h.CA.CertPEM, cert).Get(h.APIURL + "/v1/me")
	if err == nil {
		resp.Body.Close()
		t.Fatalf("foreign-CA request got HTTP %d", resp.StatusCode)
	}

	certPEM, _, _ = h.CA.IssueClient(csrPEM, "admin", "never-enrolled", time.Hour)
	cert, _ = tls.X509KeyPair(certPEM, keyPEM)
	resp, err = rawClient(h.CA.CertPEM, cert).Get(h.APIURL + "/v1/me")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unregistered device: %v %v", err, resp)
	}
	resp.Body.Close()
}

func TestCertExpiryAndRenewal(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{ClientTTL: 3 * time.Second})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	creds, err := alice.Renew(ctx)
	must(t, err)
	renewed, err := client.New(h.APIURL, creds)
	must(t, err)
	time.Sleep(3500 * time.Millisecond)

	if _, err := alice.Me(ctx); err == nil {
		t.Fatal("expired certificate accepted")
	}

	if _, err := renewed.Me(ctx); err == nil {
		t.Fatal("expired renewed certificate accepted")
	}

	if _, err := alice.Renew(ctx); err == nil {
		t.Fatal("expired cert renewed")
	}
}

func TestRenewBeforeExpiry(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{ClientTTL: 4 * time.Second})
	_, ops := h.Engagement("acme", "alice")
	time.Sleep(2 * time.Second)
	creds, err := ops["alice"].Renew(ctx)
	must(t, err)
	c, _ := client.New(h.APIURL, creds)
	time.Sleep(2500 * time.Millisecond)
	_, err = c.Me(ctx)
	must(t, err)
}

func TestCaseAndUnicodeCollisions(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]
	_, err := alice.Put(ctx, "acme", "context/hosts/Web01.md", []byte("a"), client.PutOptions{})
	must(t, err)
	_, err = bob.Put(ctx, "acme", "context/hosts/web01.md", []byte("b"), client.PutOptions{})
	wantStatus(t, err, 409, "case-colliding create")

	_, err = alice.Put(ctx, "acme", "operators/alice/café.md", []byte("nfd"), client.PutOptions{})
	must(t, err)
	f, err := bob.Get(ctx, "acme", "operators/alice/café.md")
	must(t, err)
	if string(f.Data) != "nfd" {
		t.Fatal("NFC lookup failed")
	}

	must(t, alice.Delete(ctx, "acme", "context/hosts/Web01.md", ""))
	_, err = bob.Put(ctx, "acme", "context/hosts/web01.md", []byte("b"), client.PutOptions{})
	must(t, err)
}

func TestCreateOnlyAndDeleteRecreate(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]
	_, err := alice.Put(ctx, "acme", "context/findings/x--alice.md", []byte("1"), client.PutOptions{IfNoneMatch: true})
	must(t, err)
	_, err = alice.Put(ctx, "acme", "context/findings/x--alice.md", []byte("2"), client.PutOptions{IfNoneMatch: true})
	wantStatus(t, err, 412, "create-only on existing")

	wantStatus(t, bob.Delete(ctx, "acme", "context/findings/x--alice.md", ""), 403, "bob deletes alice shared")
	must(t, alice.Delete(ctx, "acme", "context/findings/x--alice.md", ""))
	wantStatus(t, alice.Delete(ctx, "acme", "context/findings/x--alice.md", ""), 404, "double delete")
	_, err = alice.Get(ctx, "acme", "context/findings/x--alice.md")
	wantStatus(t, err, 404, "get deleted")
	r, err := bob.Put(ctx, "acme", "context/findings/x--alice.md", []byte("bob"), client.PutOptions{})
	must(t, err)
	if r.Owner != "bob" {
		t.Fatalf("recreated owner %q", r.Owner)
	}
}

func TestFileEdgeCases(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{MaxFileSize: 1 << 20})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]

	_, err := alice.Put(ctx, "acme", "operators/alice/empty.md", nil, client.PutOptions{})
	must(t, err)
	f, err := alice.Get(ctx, "acme", "operators/alice/empty.md")
	must(t, err)
	if len(f.Data) != 0 {
		t.Fatal("empty file not empty")
	}

	bin := make([]byte, 300_000)
	for i := range bin {
		bin[i] = byte(i * 7)
	}
	_, err = alice.Put(ctx, "acme", "operators/alice/raw/shot.png", bin, client.PutOptions{})
	must(t, err)
	f, err = alice.Get(ctx, "acme", "operators/alice/raw/shot.png")
	must(t, err)
	if !bytes.Equal(f.Data, bin) {
		t.Fatal("binary corrupted")
	}

	_, err = alice.Put(ctx, "acme", "operators/alice/raw/huge.xml", make([]byte, 1<<20+1), client.PutOptions{})
	wantStatus(t, err, 413, "oversize file")

	cert, _ := tls.X509KeyPair([]byte(alice.Credentials().CertPEM), []byte(alice.Credentials().KeyPEM))
	req, _ := http.NewRequest(http.MethodPut, h.APIURL+"/v1/eng/acme/files/operators/alice/h.md", strings.NewReader("abc"))
	req.Header.Set("X-Content-SHA256", strings.Repeat("0", 64))
	resp, err := rawClient(h.CA.CertPEM, cert).Do(req)
	must(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("hash mismatch status %d", resp.StatusCode)
	}

	var last int64
	for i := range 100 {
		r, err := alice.Put(ctx, "acme", "operators/alice/status.md", []byte(fmt.Sprint(i)), client.PutOptions{})
		must(t, err)
		if r.Seq <= last {
			t.Fatalf("seq not increasing: %d after %d", r.Seq, last)
		}
		last = r.Seq
	}
	f, _ = alice.Get(ctx, "acme", "operators/alice/status.md")
	if string(f.Data) != "99" {
		t.Fatalf("last write = %q", f.Data)
	}
}

func TestConcurrentOperators(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	names := []string{"a1", "a2", "a3", "a4", "a5", "a6"}
	_, ops := h.Engagement("acme", names...)
	var wg sync.WaitGroup
	errs := make(chan error, 1000)
	for _, n := range names {
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			for i := range 20 {
				if _, err := ops[n].Put(ctx, "acme", fmt.Sprintf("operators/%s/scans/%d.md", n, i), []byte(n), client.PutOptions{}); err != nil {
					errs <- err
				}

				_, err := ops[n].Put(ctx, "acme", fmt.Sprintf("operators/a1/notes/%s-%d.md", n, i), []byte(n), client.PutOptions{})
				if (n == "a1") != (err == nil) {
					errs <- fmt.Errorf("%s writing a1 folder: %w", n, err)
				}
			}
		}(n)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	snap, err := ops["a2"].Snapshot(ctx, "acme")
	must(t, err)
	if len(snap.Files) != len(names)*20+20 {
		t.Fatalf("snapshot has %d files", len(snap.Files))
	}
}

func TestStorageOutageNoCorruption(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	r1, err := alice.Put(ctx, "acme", "operators/alice/n.md", []byte("good"), client.PutOptions{})
	must(t, err)
	h.Blobs.Fail.Store(true)
	_, err = alice.Put(ctx, "acme", "operators/alice/n.md", []byte("lost"), client.PutOptions{})
	wantStatus(t, err, 502, "write during outage")
	_, err = alice.Get(ctx, "acme", "operators/alice/n.md")
	wantStatus(t, err, 502, "read during outage")
	h.Blobs.Fail.Store(false)
	f, err := alice.Get(ctx, "acme", "operators/alice/n.md")
	must(t, err)
	if string(f.Data) != "good" || f.ETag != r1.ETag {
		t.Fatalf("after outage: %q", f.Data)
	}

	page, _ := alice.Changes(ctx, "acme", r1.Seq, 0)
	if len(page.Changes) != 0 {
		t.Fatalf("phantom change after failed upload: %+v", page.Changes)
	}
}

func TestChangesCompactionAndResync(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	alice, bob := ops["alice"], ops["bob"]
	var mid int64
	for i := range 10 {
		r, err := alice.Put(ctx, "acme", fmt.Sprintf("operators/alice/%d.md", i), []byte("x"), client.PutOptions{})
		must(t, err)
		if i == 4 {
			mid = r.Seq
		}
	}

	var got int
	cur := int64(0)
	for {
		p, err := bob.Changes(ctx, "acme", cur, 3)
		must(t, err)
		got += len(p.Changes)
		cur = p.Next
		if !p.More {
			break
		}
	}
	if got != 10 {
		t.Fatalf("paged %d changes", got)
	}

	must(t, h.Store.Compact(ctx, "acme", mid))
	_, err := bob.Changes(ctx, "acme", 1, 0)
	wantStatus(t, err, 410, "expired cursor")
	snap, err := bob.Snapshot(ctx, "acme")
	must(t, err)
	if len(snap.Files) != 10 {
		t.Fatalf("resync snapshot %d files", len(snap.Files))
	}
	p, err := bob.Changes(ctx, "acme", snap.Seq, 0)
	must(t, err)
	if len(p.Changes) != 0 {
		t.Fatal("changes after fresh snapshot")
	}
}

func TestEventsStream(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	cert, _ := tls.X509KeyPair([]byte(ops["bob"].Credentials().CertPEM), []byte(ops["bob"].Credentials().KeyPEM))
	hc := rawClient(h.CA.CertPEM, cert)
	hc.Timeout = 0
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, h.APIURL+"/v1/eng/acme/events", nil)
	resp, err := hc.Do(req)
	must(t, err)
	defer resp.Body.Close()
	_, err = ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if sc.Text() == "event: seq" {
			return
		}
	}
	t.Fatal("no SSE event for write")
}

func TestAuditRecordsDenials(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	_, _ = ops["bob"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	n, err := h.Store.CountAudit(ctx, "put", false)
	must(t, err)
	if n != 1 {
		t.Fatalf("denied puts audited = %d", n)
	}
}

func TestHealthReportsVersion(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	resp, err := rawClient(h.CA.CertPEM).Get(h.EnrollURL + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct{ Status, Version string }
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || body.Status != "ok" || body.Version == "" {
		t.Fatalf("health: %d %+v", resp.StatusCode, body)
	}
}
