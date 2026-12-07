package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func FuzzUnquoteETag(f *testing.F) {
	for _, s := range []string{`"abc"`, `W/"abc"`, ` "abc" `, `abc`, `""`, `"`, `W/`, "\"é\""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		u := unquoteETag(s)
		if strings.HasPrefix(u, `"`) || strings.HasSuffix(u, `"`) {
			t.Fatalf("unquoteETag(%q) = %q keeps a quote", s, u)
		}
		if !strings.HasPrefix(s, `"`) && !strings.HasSuffix(s, `"`) {
			if got := unquoteETag(quoteETag(s)); got != s {
				t.Fatalf("round trip %q -> %q", s, got)
			}
		}
	})
}

func zipOf(tb testing.TB, files map[string][]byte, m *manifest) []byte {
	tb.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			tb.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	if m != nil {
		w, _ := zw.Create(manifestName)
		_ = json.NewEncoder(w).Encode(m)
	}
	if err := zw.Close(); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func FuzzVerifyZip(f *testing.F) {
	content := []byte("# notes\n")
	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	expected := map[string]string{"shared/a.md": sha}
	good := zipOf(f, map[string][]byte{"shared/a.md": content},
		&manifest{Engagement: "acme", Files: []manifestEntry{{Path: "shared/a.md", SHA: sha, Size: int64(len(content))}}})
	f.Add(good)
	f.Add(zipOf(f, map[string][]byte{"shared/a.md": []byte("tampered")},
		&manifest{Engagement: "acme", Files: []manifestEntry{{Path: "shared/a.md", SHA: sha}}}))
	f.Add(zipOf(f, map[string][]byte{"shared/a.md": content}, nil))
	f.Add([]byte("PK\x03\x04 not really a zip"))
	f.Add([]byte{})
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, data []byte) {
		p := filepath.Join(dir, "a.zip")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		m, err := verifyZip(p, expected)
		if err != nil {
			if bytes.Equal(data, good) {
				t.Fatalf("good archive rejected: %v", err)
			}
			return
		}
		if len(m.Files) != 1 || m.Files[0].Path != "shared/a.md" || m.Files[0].SHA != sha {
			t.Fatalf("accepted a mismatching manifest: %+v", m)
		}

		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, zf := range zr.File {
			if zf.Name == "shared/a.md" {
				if err := checkEntry(zf, sha); err != nil {

					continue
				}
				return
			}
		}
		t.Fatal("accepted without a matching entry")
	})
}
