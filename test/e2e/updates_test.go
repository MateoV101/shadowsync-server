package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MateoV101/shadowsync-server/testserver/fakegh"
)

func fakeRelease(repo, tag, comp string, extra map[string]string, files map[string][]byte) fakegh.Release {
	m := map[string]string{"component": comp, "version": strings.TrimPrefix(tag, "v")}
	for k, v := range extra {
		m[k] = v
	}
	rj, _ := json.Marshal(m)
	f := map[string][]byte{"release.json": rj}
	for k, v := range files {
		f[k] = v
	}
	return fakegh.Release{Repo: repo, Tag: tag, Files: f, Published: time.Now().UTC()}
}

func TestVersionsAndUpdateSettings(t *testing.T) {
	t.Parallel()
	gh := fakegh.New()
	ghs := httptest.NewServer(gh)
	t.Cleanup(ghs.Close)
	gh.Add(fakeRelease("shadowsync-cli", "v1.0.0", "ss", nil, map[string][]byte{"ss_1.0.0_darwin_arm64.tar.gz": []byte("a")}))
	r := fakeRelease("shadowsync-cli", "v1.0.1", "ss", nil, map[string][]byte{"ss_1.0.1_darwin_arm64.tar.gz": []byte("b")})
	r.Published = r.Published.Add(time.Minute)
	gh.Add(r)
	gh.Add(fakeRelease("shadowsync-obsidian-plugin", "1.0.1", "plugin", nil, map[string][]byte{"shadowsync-plugin_1.0.1.zip": []byte("p")}))
	gh.Add(fakeRelease("shadowsync-server", "v1.1.0", "server", nil, nil))

	h := Start(t, Options{Version: "1.0.0", ReleasesAPI: ghs.URL})
	admin := h.adminConsole()

	out := admin.want(200, http.MethodGet, "settings/updates", nil)
	st := out["settings"].(map[string]any)
	if st["enabled"] != true || st["owner"] != "MateoV101" || st["token_set"] != nil || out["checked_at"] != nil {
		t.Fatalf("defaults: %v", out)
	}
	out = admin.want(200, "POST", "settings/updates/check", map[string]any{})
	if out["last_error"] != "" || out["checked_at"] == nil || out["server_update"] != true {
		t.Fatalf("check: %v", out)
	}
	rec := out["recommended"].(map[string]any)
	if rec["ss"].(map[string]any)["version"] != "1.0.1" || rec["plugin"].(map[string]any)["version"] != "1.0.1" {
		t.Fatalf("recommended: %v", rec)
	}
	if code, out := admin.do("PUT", "settings/updates", map[string]any{"enabled": true, "owner": "bad/owner"}, nil); code != 400 {
		t.Fatalf("bad owner: %d %v", code, out)
	}
	out = admin.want(200, "PUT", "settings/updates", map[string]any{"enabled": false, "owner": "someone"})
	if st := out["settings"].(map[string]any); st["enabled"] != false || st["owner"] != "someone" {
		t.Fatalf("saved: %v", out)
	}
	admin.want(200, "PUT", "settings/updates", map[string]any{"enabled": true, "owner": "MateoV101"})
	if !strings.Contains(h.auditRows(t), "update-settings") {
		t.Fatal("settings change not audited")
	}

	tmp := admin.want(201, "POST", "users", map[string]any{"name": "bob"})["temporary_password"].(string)
	bob := signInFirstTime(t, h, "bob", tmp)
	for _, p := range []struct{ m, path string }{{http.MethodGet, "settings/updates"}, {"PUT", "settings/updates"}, {"POST", "settings/updates/check"}} {
		if code, _ := bob.do(p.m, p.path, map[string]any{}, nil); code != 403 {
			t.Errorf("member %s %s = %d, want 403", p.m, p.path, code)
		}
	}
	v := bob.want(200, http.MethodGet, "versions", nil)
	if v["server"] != "1.0.0" || v["recommended_ss"] != "1.0.1" || v["server_update"] != true {
		t.Fatalf("console versions: %v", v)
	}
	if me := bob.want(200, http.MethodGet, "me", nil); me["version"] != "1.0.0" {
		t.Fatalf("console me: %v", me)
	}

	dev := h.NewDevice(h.Admin)
	hc := rawClientFor(t, h, dev)
	get := func(path string, hdr map[string]string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, h.APIURL+path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := hc.Do(req)
		must(t, err)
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, resp.StatusCode, body)
		}
		var m map[string]any
		must(t, json.Unmarshal(body, &m))
		return m
	}
	vs := get("/v1/versions", map[string]string{"User-Agent": "ss/1.0.0 (darwin/arm64)", "X-SS-Plugin": "1.0.0"})
	ss := vs["ss"].(map[string]any)
	dl := ss["download"].(map[string]any)
	if ss["version"] != "1.0.1" || dl["name"] != "ss_1.0.1_darwin_arm64.tar.gz" || len(dl["sha256"].(string)) != 64 {
		t.Fatalf("versions: %v", vs)
	}
	if c := vs["client"].(map[string]any); c["accepted"] != true || c["update_available"] != true || c["required"] != false {
		t.Fatalf("client verdict: %v", c)
	}
	if vs := get("/v1/versions?os=linux&arch=amd64", map[string]string{"User-Agent": "ss/0.9.0"}); vs["client"].(map[string]any)["required"] != true || vs["ss"].(map[string]any)["download"] != nil {
		t.Fatalf("old client / no linux asset: %v", vs)
	}
	me := get("/v1/me", map[string]string{"User-Agent": "ss/1.0.0 (darwin/arm64)"})
	if brief := me["versions"].(map[string]any); brief["recommended_ss"] != "1.0.1" || brief["server"] != "1.0.0" {
		t.Fatalf("me versions: %v", brief)
	}

	devs := admin.want200List(t, "devices")
	found := false
	for _, d := range devs {
		if d["id"] == dev.Credentials().Device {
			found = true
			if d["client_platform"] != "darwin/arm64" || d["plugin_version"] != "1.0.0" {
				t.Fatalf("device row: %v", d)
			}
		}
	}
	if !found {
		t.Fatal("device not listed")
	}
}

func (c *consoleClient) want200List(t *testing.T, path string) []map[string]any {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, c.base+"/console/api/"+path, nil)
	resp, err := c.hc.Do(req)
	must(t, err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", path, resp.StatusCode)
	}
	var out []map[string]any
	must(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}
