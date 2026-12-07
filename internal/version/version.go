package version

import (
	"strconv"
	"strings"
)

const MinClient = "1.0.0"

type V struct {
	Major, Minor, Patch int
	Pre                 string
}

func Parse(s string) (V, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s, _, _ = strings.Cut(s, "+")
	core, pre, dash := strings.Cut(s, "-")
	if dash && pre == "" {
		return V{}, false
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return V{}, false
	}
	var n [3]int
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return V{}, false
		}
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return V{}, false
		}
		n[i] = x
	}
	return V{Major: n[0], Minor: n[1], Patch: n[2], Pre: pre}, true
}

func (v V) String() string {
	s := strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

func Compare(a, b V) int {
	for _, d := range [3]int{a.Major - b.Major, a.Minor - b.Minor, a.Patch - b.Patch} {
		if d != 0 {
			if d < 0 {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.Pre == b.Pre:
		return 0
	case a.Pre == "":
		return 1
	case b.Pre == "":
		return -1
	}
	return comparePre(a.Pre, b.Pre)
}

func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, xerr := strconv.Atoi(as[i])
		y, yerr := strconv.Atoi(bs[i])
		switch {
		case xerr == nil && yerr == nil:
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}

func Less(a, b string) bool {
	x, okx := Parse(a)
	y, oky := Parse(b)
	return okx && oky && Compare(x, y) < 0
}

func AtLeast(v, floor string) bool {
	if floor == "" {
		return true
	}
	x, okx := Parse(v)
	y, oky := Parse(floor)
	return okx && oky && Compare(x, y) >= 0
}

type Client struct {
	Name     string `json:"name,omitempty"`
	Version  string `json:"version,omitempty"`
	Platform string `json:"platform,omitempty"`
}

func ParseUserAgent(ua string) (Client, bool) {
	name, rest, ok := strings.Cut(strings.TrimSpace(ua), "/")
	if !ok || name != "ss" {
		return Client{}, false
	}
	ver, plat, _ := strings.Cut(rest, " ")
	if _, ok := Parse(ver); !ok {
		return Client{}, false
	}
	plat = strings.TrimSpace(plat)
	if strings.HasPrefix(plat, "(") && strings.HasSuffix(plat, ")") {
		plat = plat[1 : len(plat)-1]
	} else {
		plat = ""
	}
	if !ValidPlatform(plat) {
		plat = ""
	}
	return Client{Name: name, Version: strings.TrimPrefix(ver, "v"), Platform: plat}, true
}

func ValidPlatform(p string) bool {
	goos, arch, ok := strings.Cut(p, "/")
	return ok && token(goos) && token(arch)
}

func token(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func Clean(s string) string {
	if v, ok := Parse(s); ok {
		return v.String()
	}
	return ""
}
