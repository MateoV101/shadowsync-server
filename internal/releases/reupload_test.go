package releases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

func TestReuploadedAssetRefreshesChecksum(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	rel := ssRelease("1.0.0", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil)
	gh.Add(rel)
	const name = "ss_1.0.0_darwin_arm64.tar.gz"
	sum := func(c *Cache) string {
		t.Helper()
		for _, r := range c.Repos[SS].Releases {
			for _, a := range r.Assets {
				if a.Name == name {
					return a.SHA256
				}
			}
		}
		t.Fatalf("no %s in %+v", name, c.Repos[SS])
		return ""
	}
	c, err := w.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := sum(&c)

	fixed := []byte("MAC 1.0.0")
	if len(fixed) != len(rel.Files[name]) {
		t.Fatal("the re-upload must keep the size")
	}
	h := sha256.Sum256(fixed)
	var sums string
	for _, n := range []string{name, "ss_1.0.0_linux_amd64.tar.gz", "ss_1.0.0_windows_amd64.zip"} {
		b := rel.Files[n]
		if n == name {
			b = fixed
		}
		s := sha256.Sum256(b)
		sums += fmt.Sprintf("%s  %s\n", hex.EncodeToString(s[:]), n)
	}
	gh.SetFile("shadowsync-cli", "v1.0.0", name, fixed)
	gh.SetFile("shadowsync-cli", "v1.0.0", "checksums.txt", []byte(sums))

	c, err = w.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sum(&c), hex.EncodeToString(h[:]); got != want || got == old {
		t.Fatalf("checksum after a same-size re-upload = %s, want %s (old %s)", got, want, old)
	}
}

func TestCacheWithoutAssetIDsIsReread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, gh, _ := setup(t, "1.0.0")
	gh.Add(ssRelease("1.0.0", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil))
	c, err := w.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prev := c.Repos[SS]
	if prev.ETag == "" || len(prev.Releases) != 1 {
		t.Fatalf("first check: %+v", prev)
	}
	old := prev.Releases[0]
	old.MetaAssets = nil
	for i := range old.Assets {
		old.Assets[i].ID, old.Assets[i].Updated, old.Assets[i].SHA256 = 0, time.Time{}, "stale"
	}
	gets := gh.Gets.Load()
	got, err := w.fetchRepo(ctx, Settings{Enabled: true, Owner: "MateoV101"}, SS, repoState{ETag: prev.ETag, Releases: []Release{old}})
	if err != nil {
		t.Fatal(err)
	}
	if gh.Gets.Load() == gets || len(got.Releases) != 1 || len(got.Releases[0].MetaAssets) != 2 || got.Releases[0].Assets[0].SHA256 == "stale" {
		t.Fatalf("a cache from before asset ids was kept: %+v", got)
	}
}
