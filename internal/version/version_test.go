package version

import "testing"

func TestParseCompare(t *testing.T) {
	order := []string{"0.9.1", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta", "1.0.0-rc.1", "1.0.0", "v1.0.1", "1.2.0", "1.10.0", "2.0.0"}
	for i := range order {
		for j := range order {
			a, ok := Parse(order[i])
			b, ok2 := Parse(order[j])
			if !ok || !ok2 {
				t.Fatalf("parse %q %q", order[i], order[j])
			}
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
	for _, bad := range []string{"", "dev", "1.0", "1.0.0.0", "01.0.0", "1.x.0", "-1.0.0", "1.0.0-"} {
		if v, ok := Parse(bad); ok {
			t.Errorf("Parse(%q) = %v, want failure", bad, v)
		}
	}
	if v, ok := Parse("v1.2.3+build.5"); !ok || v.String() != "1.2.3" {
		t.Errorf("build metadata: %v %v", v, ok)
	}
	if !AtLeast("1.0.0", "") || !AtLeast("1.2.0", "1.0.0") || AtLeast("0.9.0", "1.0.0") || AtLeast("dev", "1.0.0") {
		t.Error("AtLeast")
	}
	if !Less("1.0.0", "1.0.1") || Less("dev", "1.0.0") {
		t.Error("Less")
	}
}

func TestParseUserAgent(t *testing.T) {
	for ua, want := range map[string]Client{
		"ss/1.0.0 (darwin/arm64)":    {Name: "ss", Version: "1.0.0", Platform: "darwin/arm64"},
		"ss/v1.2.3 (windows/amd64)":  {Name: "ss", Version: "1.2.3", Platform: "windows/amd64"},
		"ss/1.0.0":                   {Name: "ss", Version: "1.0.0"},
		"ss/1.0.0 (<script>/x)":      {Name: "ss", Version: "1.0.0"},
		"ss/1.0.0 (darwin/arm64) xx": {Name: "ss", Version: "1.0.0"},
	} {
		got, ok := ParseUserAgent(ua)
		if !ok || got != want {
			t.Errorf("ParseUserAgent(%q) = %+v %v, want %+v", ua, got, ok, want)
		}
	}
	for _, ua := range []string{"", "Go-http-client/1.1", "ss/dev", "curl/8.0.0", "ss"} {
		if _, ok := ParseUserAgent(ua); ok {
			t.Errorf("ParseUserAgent(%q) accepted", ua)
		}
	}
}
