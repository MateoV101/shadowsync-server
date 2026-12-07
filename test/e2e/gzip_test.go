package e2e

import (
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	client "github.com/MateoV101/shadowsync-server/internal/testclient"
)

func nmapXML(hosts int) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><nmaprun scanner="nmap">`)
	for i := range hosts {
		fmt.Fprintf(&b, `<host><status state="up"/><address addr="10.10.%d.%d" addrtype="ipv4"/><ports>`, i/250, i%250)
		for _, p := range []int{22, 80, 443, 445} {
			fmt.Fprintf(&b, `<port protocol="tcp" portid="%d"><state state="open" reason="syn-ack"/><service name="svc%d" product="Product" version="1.%d"/></port>`, p, p, i%7)
		}
		b.WriteString(`</ports></host>`)
	}
	b.WriteString(`</nmaprun>`)
	return []byte(b.String())
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	w.Close()
	return buf.Bytes()
}

func gzipClient(t *testing.T, h *Harness, c *client.Client) *http.Client {
	t.Helper()
	cr := c.Credentials()
	cert, err := tls.X509KeyPair([]byte(cr.CertPEM), []byte(cr.KeyPEM))
	must(t, err)
	return rawClient(h.CA.CertPEM, cert)
}

func TestGzipTraffic(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{MaxFileSize: 4 << 20})
	_, ops := h.Engagement("acme", "alice")
	a := ops["alice"]
	xml := nmapXML(2000)
	if _, err := a.Put(ctx, "acme", "operators/alice/collected/raw/nmap/big.xml", xml, client.PutOptions{}); err != nil {
		t.Fatal(err)
	}

	got, err := a.Get(ctx, "acme", "operators/alice/collected/raw/nmap/big.xml")
	if err != nil || !bytes.Equal(got.Data, xml) || got.ETag != shaHex(xml) {
		t.Fatalf("gzip round trip: %v", err)
	}
	hc := gzipClient(t, h, a)
	get := func(path, accept string) *http.Response {
		req, _ := http.NewRequest(http.MethodGet, h.APIURL+path, nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		resp, err := hc.Do(req)
		must(t, err)
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	resp := get("/v1/eng/acme/files/operators/alice/collected/raw/nmap/big.xml", "gzip")
	wire, _ := io.ReadAll(resp.Body)
	if resp.Header.Get("Content-Encoding") != "gzip" || len(wire) > len(xml)/5 {
		t.Fatalf("download not compressed: enc=%q %d of %d bytes", resp.Header.Get("Content-Encoding"), len(wire), len(xml))
	}
	t.Logf("nmap XML %d KiB → %d KiB on the wire (%.0f%% smaller)", len(xml)>>10, len(wire)>>10, 100-100*float64(len(wire))/float64(len(xml)))
	if resp := get("/v1/eng/acme/files/operators/alice/collected/raw/nmap/big.xml", ""); resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("compressed without Accept-Encoding")
	}
	if resp := get("/v1/eng/acme/files/operators/alice/collected/raw/nmap/big.xml", "gzip;q=0"); resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("compressed despite q=0")
	}

	_, err = a.Put(ctx, "acme", "operators/alice/assets/small.md", []byte("tiny"), client.PutOptions{})
	must(t, err)
	_, err = a.Put(ctx, "acme", "operators/alice/loot/shot.png", bytes.Repeat([]byte("PNG"), 5000), client.PutOptions{})
	must(t, err)
	for _, p := range []string{"operators/alice/assets/small.md", "operators/alice/loot/shot.png"} {
		if r := get("/v1/eng/acme/files/"+p, "gzip"); r.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s should not be compressed", p)
		}
	}

	for i := range 50 {
		_, err := a.Put(ctx, "acme", fmt.Sprintf("operators/alice/assets/n%02d.md", i), []byte(fmt.Sprintf("note %d", i)), client.PutOptions{})
		must(t, err)
	}
	if r := get("/v1/eng/acme/snapshot", "gzip"); r.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("snapshot not compressed")
	}

	page, err := a.Changes(ctx, "acme", 0, 1000)
	must(t, err)
	if len(page.Changes) < 53 {
		t.Fatalf("changes through gzip: %d", len(page.Changes))
	}
}

func TestGzipUploadHostile(t *testing.T) {
	t.Parallel()
	h := Start(t, Options{MaxFileSize: 1 << 20})
	_, ops := h.Engagement("acme", "alice")
	hc := gzipClient(t, h, ops["alice"])
	put := func(path string, body []byte, hdr map[string]string) int {
		req, _ := http.NewRequest(http.MethodPut, h.APIURL+"/v1/eng/acme/files/"+path, bytes.NewReader(body))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := hc.Do(req)
		must(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	bomb := gz(make([]byte, 50<<20))
	if code := put("operators/alice/bomb.txt", bomb, map[string]string{"Content-Encoding": "gzip"}); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("gzip bomb: %d", code)
	}
	if code := put("operators/alice/bad.txt", []byte("not gzip at all"), map[string]string{"Content-Encoding": "gzip"}); code != 400 {
		t.Fatalf("invalid gzip: %d", code)
	}
	trunc := gz(bytes.Repeat([]byte("abc"), 10000))
	if code := put("operators/alice/trunc.txt", trunc[:len(trunc)-10], map[string]string{"Content-Encoding": "gzip"}); code != 400 {
		t.Fatalf("truncated gzip: %d", code)
	}
	if code := put("operators/alice/br.txt", []byte("x"), map[string]string{"Content-Encoding": "br"}); code != 415 {
		t.Fatalf("unsupported encoding: %d", code)
	}
	data := bytes.Repeat([]byte("hello "), 1000)
	if code := put("operators/alice/hash.txt", gz(data), map[string]string{"Content-Encoding": "gzip", "X-Content-SHA256": shaHex([]byte("other"))}); code != 400 {
		t.Fatalf("hash mismatch through gzip: %d", code)
	}
	if code := put("operators/alice/ok.txt", gz(data), map[string]string{"Content-Encoding": "gzip", "X-Content-SHA256": shaHex(data)}); code != 201 {
		t.Fatalf("valid gzip upload: %d", code)
	}
	got, err := ops["alice"].Get(ctx, "acme", "operators/alice/ok.txt")
	if err != nil || !bytes.Equal(got.Data, data) {
		t.Fatal("stored content must be the inflated bytes")
	}

	for _, p := range []string{"bomb.txt", "bad.txt", "trunc.txt", "br.txt", "hash.txt"} {
		if _, err := ops["alice"].Get(ctx, "acme", "operators/alice/"+p); client.StatusOf(err) != 404 {
			t.Errorf("%s: %v", p, err)
		}
	}
}
