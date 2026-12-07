package e2e

import (
	"net/http"
	"strings"
	"testing"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func TestConsoleDevicesOverview(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{EnrollRate: 100})
	admin := h.adminConsole()
	alice := admin.newMember("alice")
	admin.newMember("bob")

	out := alice.want(201, "POST", "me/enroll-codes", map[string]any{"device_name": "kali"})
	creds, err := client.Login(ctx, h.EnrollURL, out["code"].(string), "")
	must(t, err)
	dev, err := client.New(h.APIURL, creds)
	must(t, err)
	_, err = dev.Me(ctx)
	must(t, err)

	admin.want(201, "POST", "users/bob/enroll-codes", map[string]any{"device_name": "laptop"})

	devs := admin.raw("GET", "devices")
	if !strings.Contains(devs, `"operator":"alice"`) || !strings.Contains(devs, creds.Device) || !strings.Contains(devs, `"last_seen"`) {
		t.Fatalf("admin device list: %s", devs)
	}
	codes := admin.raw("GET", "enroll-codes")
	if !strings.Contains(codes, `"user":"bob"`) || !strings.Contains(codes, "laptop") || strings.Contains(codes, `"user":"alice"`) {
		t.Fatalf("admin pending codes (alice's was used): %s", codes)
	}
	alice.want(403, "GET", "devices", nil)
	alice.want(403, "GET", "enroll-codes", nil)
	if mine := alice.raw("GET", "me/devices"); !strings.Contains(mine, creds.Device) || !strings.Contains(mine, `"last_seen"`) {
		t.Fatalf("own devices: %s", mine)
	}

	for p, want := range map[string]int{"/devices": http.StatusOK, "/keys": http.StatusNotFound,
		"/operators": http.StatusNotFound, "/admins": http.StatusNotFound} {
		resp, err := alice.hc.Get(alice.base + p)
		must(t, err)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: %d, want %d", p, resp.StatusCode, want)
		}
	}
}
