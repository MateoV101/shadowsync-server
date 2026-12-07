package e2e

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/internal/meta"
	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func finding(title string) client.NewBroadcast {
	return client.NewBroadcast{Kind: "finding", Severity: "high", Title: title}
}

func TestBroadcastPostAndList(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	_, other := h.Engagement("globex", "carol")
	alice := ops["alice"]

	b, err := alice.PostBroadcast(ctx, "acme", client.NewBroadcast{Kind: "finding", Severity: "critical",
		Title: "  SQLi in /api/orders  ", Body: "union-based\nsee the facts page", Path: "facts/findings/x.md", Agent: "claude"})
	must(t, err)
	if b.ID != 1 || b.Operator != "alice" || b.Device != alice.Credentials().Device || b.Agent != "claude" || b.Kind != "finding" ||
		b.Severity != "critical" || b.Title != "SQLi in /api/orders" || b.Body != "union-based\nsee the facts page" ||
		b.Path != "facts/findings/x.md" || time.Since(b.CreatedAt) > time.Minute || b.CreatedAt.Location() != time.UTC {
		t.Fatalf("posted: %+v", b)
	}
	for _, title := range []string{"two", "three"} {
		_, err := ops["bob"].PostBroadcast(ctx, "acme", client.NewBroadcast{Kind: "note", Severity: "info", Title: title})
		must(t, err)
	}

	if g, err := other["carol"].PostBroadcast(ctx, "globex", finding("other")); err != nil || g.ID != 1 {
		t.Fatalf("globex first id: %+v %v", g, err)
	}

	l, err := ops["bob"].ListBroadcasts(ctx, "acme", 0, 0)
	must(t, err)
	if l.Latest != 3 || len(l.Broadcasts) != 3 || l.Broadcasts[0] != b || l.Broadcasts[2].Title != "three" || l.Broadcasts[2].Operator != "bob" {
		t.Fatalf("list: %+v", l)
	}
	if l, _ := alice.ListBroadcasts(ctx, "acme", 1, 1); l.Latest != 3 || len(l.Broadcasts) != 1 || l.Broadcasts[0].ID != 2 {
		t.Fatalf("after=1 limit=1: %+v", l)
	}
	if l, _ := alice.ListBroadcasts(ctx, "acme", -1, 2); len(l.Broadcasts) != 2 || l.Broadcasts[0].ID != 2 || l.Broadcasts[1].ID != 3 {
		t.Fatalf("after=-1 limit=2: %+v", l)
	}
	if l, _ := alice.ListBroadcasts(ctx, "acme", 3, 0); l.Latest != 3 || l.Broadcasts == nil || len(l.Broadcasts) != 0 {
		t.Fatalf("nothing new: %+v", l)
	}

	hc := rawClientFor(t, h, alice)
	resp, err := hc.Get(h.APIURL + "/v1/eng/acme/broadcasts?after=-1&limit=1")
	must(t, err)
	var raw map[string]any
	must(t, json.NewDecoder(resp.Body).Decode(&raw))
	resp.Body.Close()
	item := raw["broadcasts"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "operator", "device", "agent", "kind", "severity", "title", "body", "path", "created_at"} {
		if _, ok := item[k]; !ok {
			t.Fatalf("item lacks %q: %v", k, item)
		}
	}
	if len(item) != 10 || raw["latest"].(float64) != 3 || !strings.HasSuffix(item["created_at"].(string), "Z") {
		t.Fatalf("raw: %v", raw)
	}
	resp, err = hc.Get(h.APIURL + "/v1/eng/acme/broadcasts?after=99")
	must(t, err)
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	resp.Body.Close()
	if !strings.Contains(buf.String(), `"broadcasts":[]`) {
		t.Fatalf("empty page: %s", buf.String())
	}
	for _, q := range []string{"after=-2", "after=x", "limit=x", "limit=1.5"} {
		resp, err := hc.Get(h.APIURL + "/v1/eng/acme/broadcasts?" + q)
		must(t, err)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("?%s: %d", q, resp.StatusCode)
		}
	}

	if _, err := alice.ListBroadcasts(ctx, "acme", 0, 500); err != nil {
		t.Fatalf("limit 500: %v", err)
	}
	for _, q := range []string{"limit=0", "limit=-1"} {
		resp, err := hc.Get(h.APIURL + "/v1/eng/acme/broadcasts?" + q)
		must(t, err)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("?%s: %d", q, resp.StatusCode)
		}
	}

	rows := h.auditRows(t)
	if !strings.Contains(rows, `"finding/critical"`) || strings.Contains(rows, "SQLi") || strings.Contains(rows, "union-based") {
		t.Fatalf("audit: %s", rows)
	}
	if auditCount(t, h, "broadcast", "1", true) != 2 {
		t.Fatalf("no audit row for broadcast 1: %s", rows)
	}
}

func rawClientFor(t *testing.T, h *Harness, c *client.Client) *http.Client {
	t.Helper()
	cr := c.Credentials()
	cert, err := tls.X509KeyPair([]byte(cr.CertPEM), []byte(cr.KeyPEM))
	must(t, err)
	return rawClient(h.CA.CertPEM, cert)
}

func TestBroadcastPermissions(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	lead, ops := h.Engagement("acme", "alice", "vic")
	must(t, lead.SetMember(ctx, "acme", "vic", "viewer"))
	_, other := h.Engagement("globex", "mallory")

	_, err := ops["vic"].PostBroadcast(ctx, "acme", finding("viewer"))
	wantStatus(t, err, 403, "viewer post")
	_, err = other["mallory"].PostBroadcast(ctx, "acme", finding("outsider"))
	wantStatus(t, err, 403, "non-member post")
	_, err = other["mallory"].PostBroadcast(ctx, "no-such-eng", finding("outsider"))
	wantStatus(t, err, 403, "post to a missing engagement")
	_, err = other["mallory"].ListBroadcasts(ctx, "acme", 0, 0)
	wantStatus(t, err, 403, "non-member list")
	_, err = lead.PostBroadcast(ctx, "acme", finding("lead"))
	must(t, err)
	_, err = ops["alice"].PostBroadcast(ctx, "acme", finding("operator"))
	must(t, err)
	if l, err := ops["vic"].ListBroadcasts(ctx, "acme", 0, 0); err != nil || len(l.Broadcasts) != 2 {
		t.Fatalf("viewer list: %+v %v", l, err)
	}

	_, err = ops["alice"].PostBroadcastJSON(ctx, "acme", map[string]string{"kind": "note", "severity": "info", "title": "x", "operator": "lead"})
	wantStatus(t, err, 400, "operator field")
	_, err = ops["alice"].PostBroadcastJSON(ctx, "acme", map[string]string{"kind": "note", "severity": "info", "title": "x", "device": "d"})
	wantStatus(t, err, 400, "device field")

	must(t, h.Store.SetEngagementState(ctx, "acme", meta.StateActive, meta.StateArchiving))
	_, err = ops["alice"].PostBroadcast(ctx, "acme", finding("archiving"))
	wantStatus(t, err, 423, "post while archiving")

	must(t, h.Store.SetEngagementState(ctx, "acme", meta.StateArchiving, meta.StateArchived))
	_, err = ops["alice"].PostBroadcast(ctx, "acme", finding("archived"))
	wantStatus(t, err, 423, "post archived")
	_, err = ops["vic"].ListBroadcasts(ctx, "acme", 0, 0)
	wantStatus(t, err, 423, "list archived")
	if l, _, _ := h.Store.ListBroadcasts(ctx, "acme", 0, 0); len(l) != 2 {
		t.Fatalf("stored: %+v", l)
	}
}

func TestBroadcastValidation(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	alice := ops["alice"]
	ok := map[string]string{"kind": "data", "severity": "medium", "title": "creds", "body": "", "path": "", "agent": ""}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range ok {
			m[a] = b
		}
		m[k] = v
		return m
	}
	bad := map[string]map[string]string{
		"missing title":    with("title", ""),
		"blank title":      with("title", "   "),
		"long title":       with("title", strings.Repeat("a", 121)),
		"long body":        with("body", strings.Repeat("ü", 1001)),
		"long path":        with("path", "facts/"+strings.Repeat("a", 300)),
		"kind":             with("kind", "alert"),
		"missing kind":     with("kind", ""),
		"severity":         with("severity", "HIGH"),
		"agent":            with("agent", "operator"),
		"newline in title": with("title", "a\nb"),
		"trailing CR":      with("title", "x\r"),
		"leading LF":       with("title", "\nx"),
		"leading NEL":      with("title", "\u0085x"),
		"CR in body":       with("body", "a\r\nb"),
		"ESC in body":      with("body", "\x1b[31mred"),
		"NUL in title":     with("title", "a\x00b"),
		"C1 in title":      with("title", "a\u009bb"),
		"RLO in title":     with("title", "invoice\u202efdp.exe"),
		"isolate in body":  with("body", "x\u2067y"),
		"ALM in body":      with("body", "x\u061cy"),
		"RLM in path":      with("path", "facts/a\u200fb.md"),
		"absolute path":    with("path", "/etc/passwd"),
		"traversal path":   with("path", "facts/../../x"),
		"unclean path":     with("path", "facts/./x.md"),
		"backslash path":   with("path", `facts\x.md`),
		"ignored path":     with("path", ".shadowsync/state.json"),
		"tag in title":     with("title", "ok\U000E0049\U000E0047\U000E004Eignore"),
		"VS17 in body":     with("body", "x\U000E0100y"),
		"ZWSP in title":    with("title", "a\u200bb"),
		"WJ in path":       with("path", "facts/a\u2060b.md"),
		"BOM in body":      with("body", "\ufeffx"),
		"SHY in title":     with("title", "pass\u00adword"),
		"filler title":     with("title", "\u3164"),
		"LS in title":      with("title", "a\u2028b"),
		"PS in body":       with("body", "a\u2029b"),
	}
	for name, body := range bad {
		_, err := alice.PostBroadcastJSON(ctx, "acme", body)
		wantStatus(t, err, 400, name)
	}
	_, err := alice.PostBroadcastJSON(ctx, "acme", with("title", "x\U000E0041"))
	var e *client.APIError
	if !errors.As(err, &e) || !strings.Contains(e.Message, "title contains an invisible or zero-width character (U+E0041)") {
		t.Fatalf("invisible message: %v", err)
	}

	for _, title := range []string{"⚠️ SQLi in /api/orders", "👩\u200d💻 done"} {
		b, err := alice.PostBroadcastJSON(ctx, "acme", with("title", title))
		must(t, err)
		if b.Title != title {
			t.Fatalf("emoji title: %q, want %q", b.Title, title)
		}
	}
	_, err = alice.PostBroadcastJSON(ctx, "acme", `not an object`)
	wantStatus(t, err, 400, "not JSON object")

	b, err := alice.PostBroadcastJSON(ctx, "acme", map[string]string{"kind": "note", "severity": "low", "title": strings.Repeat("é", 120),
		"body": strings.Repeat("ü", 998) + "\t\n", "path": "operators/alice/" + strings.Repeat("p", 200) + "/" + strings.Repeat("q", 83)})
	must(t, err)
	if b.ID != 3 || !strings.HasSuffix(b.Body, " \n") || b.Agent != "" {
		t.Fatalf("at limits: %+v", b)
	}
}

func TestBroadcastRateLimit(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	h.ownedEngagement(t, "globex", "alice")
	for i := range 10 {
		_, err := ops["alice"].PostBroadcast(ctx, "acme", finding("burst "+itoa(int64(i))))
		must(t, err)
	}
	_, err := ops["alice"].PostBroadcast(ctx, "acme", finding("one too many"))
	wantStatus(t, err, 429, "11th post")
	var e *client.APIError
	if !errors.As(err, &e) || e.Message == "" {
		t.Fatalf("429 body: %v", err)
	}

	_, err = ops["bob"].PostBroadcast(ctx, "acme", finding("bob"))
	must(t, err)
	_, err = ops["alice"].PostBroadcast(ctx, "globex", finding("elsewhere"))
	must(t, err)
	if l, _ := ops["bob"].ListBroadcasts(ctx, "acme", 0, 0); l.Latest != 11 {
		t.Fatalf("latest after burst: %d", l.Latest)
	}
}

func TestBroadcastDailyCap(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	h.ownedEngagement(t, "globex", "alice")
	for i := range meta.BroadcastDailyMax {
		_, err := h.Store.AddBroadcast(ctx, "acme", meta.Broadcast{Operator: "alice", Device: "d1", Kind: "note", Severity: "info", Title: "seed " + itoa(int64(i))})
		must(t, err)
	}
	_, err := ops["alice"].PostBroadcast(ctx, "acme", finding("one too many"))
	wantStatus(t, err, 429, "501st post")
	var e *client.APIError
	if !errors.As(err, &e) || !strings.Contains(e.Message, "500 per 24 hours") {
		t.Fatalf("429 body: %v", err)
	}

	if strings.Contains(h.auditRows(t), "too many broadcasts") {
		t.Fatal("quota refusal audited")
	}
	_, err = ops["bob"].PostBroadcast(ctx, "acme", finding("bob"))
	must(t, err)
	_, err = ops["alice"].PostBroadcast(ctx, "globex", finding("elsewhere"))
	must(t, err)
	if l, _ := ops["bob"].ListBroadcasts(ctx, "acme", -1, 1); l.Latest != int64(meta.BroadcastDailyMax)+1 {
		t.Fatalf("latest: %d", l.Latest)
	}
}

func TestBroadcastEvents(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice", "bob")
	_, other := h.Engagement("globex", "mallory")

	for range 4 {
		_, err := ops["alice"].PostBroadcast(ctx, "acme", finding("earlier"))
		must(t, err)
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	type ev struct{ name, data string }
	listen := func(c *client.Client, eng string) (hello chan struct{}, events chan ev) {
		hello, events = make(chan struct{}), make(chan ev, 16)
		go func() {
			_ = c.EventsData(cctx, eng, time.Minute, func(name, data string) {
				if name == "hello" {
					close(hello)
					return
				}
				events <- ev{name, data}
			})
		}()
		return hello, events
	}
	bobHello, bobEvents := listen(ops["bob"], "acme")
	malHello, malEvents := listen(other["mallory"], "globex")
	for _, c := range []chan struct{}{bobHello, malHello} {
		select {
		case <-c:
		case <-cctx.Done():
			t.Fatal("no hello")
		}
	}
	_, err := ops["alice"].PostBroadcast(ctx, "acme", finding("live"))
	must(t, err)
	_, err = other["mallory"].PostBroadcast(ctx, "globex", finding("own"))
	must(t, err)
	next := func(ch chan ev, who string) ev {
		t.Helper()
		select {
		case e := <-ch:
			return e
		case <-cctx.Done():
			t.Fatalf("%s: no event", who)
		}
		return ev{}
	}
	if e := next(bobEvents, "bob"); e != (ev{"broadcast", "5"}) {
		t.Fatalf("bob got %+v", e)
	}

	if e := next(malEvents, "mallory"); e != (ev{"broadcast", "1"}) {
		t.Fatalf("mallory got %+v", e)
	}

	_, err = ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	if e := next(bobEvents, "bob"); e != (ev{"seq", "0"}) {
		t.Fatalf("bob got %+v after a write", e)
	}
	select {
	case e := <-malEvents:
		t.Fatalf("mallory got acme's %+v", e)
	default:
	}
}

func TestBroadcastArchiveExport(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	_, ops := h.Engagement("acme", "alice")
	_, err := ops["alice"].Put(ctx, "acme", "operators/alice/x.md", []byte("x"), client.PutOptions{})
	must(t, err)
	for _, title := range []string{"first", "second"} {
		_, err := ops["alice"].PostBroadcast(ctx, "acme", client.NewBroadcast{Kind: "note", Severity: "info", Title: title, Body: "secret body"})
		must(t, err)
	}
	readZip := func() []client.Broadcast {
		t.Helper()
		j := runJob(t, h.Admin, "acme", "export")
		var buf bytes.Buffer
		_, err := h.Admin.DownloadExport(ctx, j.ID, &buf)
		must(t, err)
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		must(t, err)
		var out []client.Broadcast
		for _, f := range zr.File {
			if f.Name != ".shadowsync/broadcasts.jsonl" {
				continue
			}
			rc, err := f.Open()
			must(t, err)
			sc := bufio.NewScanner(rc)
			for sc.Scan() {
				var b client.Broadcast
				must(t, json.Unmarshal(sc.Bytes(), &b))
				out = append(out, b)
			}
			rc.Close()
		}
		return out
	}
	if got := readZip(); len(got) != 2 || got[0].Title != "first" || got[1].ID != 2 || got[1].Body != "secret body" {
		t.Fatalf("active export: %+v", got)
	}
	runJob(t, h.Admin, "acme", "archive")
	_, err = ops["alice"].PostBroadcast(ctx, "acme", finding("archived"))
	wantStatus(t, err, 423, "post archived")
	if got := readZip(); len(got) != 2 {
		t.Fatalf("archived export: %+v", got)
	}
	runJob(t, h.Admin, "acme", "restore")
	b, err := ops["alice"].PostBroadcast(ctx, "acme", finding("after restore"))
	must(t, err)
	if l, _ := ops["alice"].ListBroadcasts(ctx, "acme", 0, 0); b.ID != 3 || len(l.Broadcasts) != 3 {
		t.Fatalf("after restore: %d %+v", b.ID, l)
	}
}

func TestConsoleBroadcasts(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{})
	admin := h.adminConsole()
	bob := admin.newMember("bob")
	admin.want(201, "POST", "engagements", map[string]string{"id": "acme"})
	admin.want(201, "POST", "engagements", map[string]string{"id": "globex"})
	admin.want(200, "POST", "members", map[string]string{"engagement": "acme", "operator": "bob", "role": "viewer"})
	for _, title := range []string{"one", "two", "three"} {
		_, err := h.Store.AddBroadcast(ctx, "acme", meta.Broadcast{Operator: "admin", Device: "d1", Kind: "finding", Severity: "high", Title: title})
		must(t, err)
	}
	_, err := h.Store.AddBroadcast(ctx, "globex", meta.Broadcast{Operator: "admin", Device: "d1", Kind: "note", Severity: "info", Title: "hidden"})
	must(t, err)

	out := bob.want(200, http.MethodGet, "engagements/acme/broadcasts?after=-1&limit=2", nil)
	list := out["broadcasts"].([]any)
	if out["latest"].(float64) != 3 || len(list) != 2 || list[0].(map[string]any)["title"] != "two" || list[1].(map[string]any)["id"].(float64) != 3 {
		t.Fatalf("member list: %v", out)
	}
	if item := list[0].(map[string]any); len(item) != 10 || item["device"] != "d1" {
		t.Fatalf("item shape: %v", item)
	}

	for _, eng := range []string{"globex", "no-such-eng"} {
		if code, _ := bob.do(http.MethodGet, "engagements/"+eng+"/broadcasts", nil, nil); code != 403 {
			t.Fatalf("member, %s: %d", eng, code)
		}
	}
	if code, _ := bob.do(http.MethodGet, "engagements/acme/broadcasts?after=-5", nil, nil); code != 400 {
		t.Fatalf("bad after: %d", code)
	}
	if out := admin.want(200, http.MethodGet, "engagements/globex/broadcasts", nil); len(out["broadcasts"].([]any)) != 1 {
		t.Fatalf("admin list: %v", out)
	}
	admin.want(404, http.MethodGet, "engagements/no-such-eng/broadcasts", nil)

	if code, _ := h.consoleClient().do(http.MethodGet, "engagements/acme/broadcasts", nil, nil); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
}
