package imageref

import (
	"strings"
	"testing"
)

var hex64 = strings.Repeat("ab", 32)

func TestParse(t *testing.T) {
	ok := []struct {
		in   string
		want Ref
	}{
		{"nginx", Ref{"docker.io", "library/nginx", "latest", ""}},
		{"nginx:1.27", Ref{"docker.io", "library/nginx", "1.27", ""}},
		{"decolua/9router", Ref{"docker.io", "decolua/9router", "latest", ""}},
		{" ghcr.io/darktama/nineguard:v1.1.0 ", Ref{"ghcr.io", "darktama/nineguard", "v1.1.0", ""}},
		{"ghcr.io/a/b@sha256:" + hex64, Ref{"ghcr.io", "a/b", "", "sha256:" + hex64}},
		{"localhost:5000/app:1", Ref{"localhost:5000", "app", "1", ""}},
		{"GHCR.io/a/b", Ref{"ghcr.io", "a/b", "latest", ""}},
	}
	for _, c := range ok {
		got, err := Parse(c.in)
		if err != nil || got != c.want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{
		"", "   ", "https://ghcr.io/a/b", "http://ghcr.io/a/b", "ghcr.io/A/b",
		"sha256:" + hex64, "@sha256:" + hex64, "ghcr.io/a/b:", "ghcr.io/a/b@sha256:xyz",
		"ghcr.io/a b/c", "ghcr.io//b",
	} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %+v; want error", in, got)
		}
	}
}

func TestStrings(t *testing.T) {
	r, _ := Parse("ghcr.io/a/b:1")
	if r.Name() != "ghcr.io/a/b" || r.String() != "ghcr.io/a/b:1" || r.Pinned("sha256:x") != "ghcr.io/a/b@sha256:x" {
		t.Errorf("got %q %q %q", r.Name(), r.String(), r.Pinned("sha256:x"))
	}
	d, _ := Parse("ghcr.io/a/b@sha256:" + hex64)
	if d.String() != "ghcr.io/a/b@sha256:"+hex64 {
		t.Errorf("digest String = %q", d.String())
	}
}

func TestMatch(t *testing.T) {
	cases := []struct {
		pats []string
		ref  string
		want bool
	}{
		{[]string{"ghcr.io/kantor/*"}, "ghcr.io/kantor/app:1", true},
		{[]string{"ghcr.io/kantor/*"}, "ghcr.io/kantor/a/b", false},
		{[]string{"ghcr.io/kantor/*"}, "ghcr.io/kantorx/a", false},
		{[]string{"ghcr.io/darktama/nineguard"}, "ghcr.io/darktama/nineguard:v1.1.0", true},
		{[]string{"ghcr.io/darktama/nineguard"}, "ghcr.io/darktama/nineguard@sha256:" + hex64, true},
		{[]string{"ghcr.io/x/y:1"}, "ghcr.io/x/y:2", false},
		{[]string{"ghcr.io/x/y:1"}, "ghcr.io/x/y:1", true},
		{[]string{"ghcr.io/x/y:1"}, "ghcr.io/x/y@sha256:" + hex64, false},
		{[]string{"nginx"}, "docker.io/library/nginx:1.27", true},
		{[]string{"nginx"}, "nginx", true},
		{[]string{"nginx"}, "evil/nginx", false},
		{[]string{" GHCR.io/kantor/* "}, "ghcr.io/kantor/app", true},
		{[]string{"a/b", "ghcr.io/kantor/*"}, "ghcr.io/kantor/app", true},
		{nil, "nginx", false},
		{[]string{""}, "nginx", false},
		{[]string{"ghcr.io/*"}, "ghcr.io/a/b", false},
	}
	for _, c := range cases {
		r, err := Parse(c.ref)
		if err != nil {
			t.Fatal(err)
		}
		if got := Match(c.pats, r); got != c.want {
			t.Errorf("Match(%q, %q) = %v; want %v", c.pats, c.ref, got, c.want)
		}
	}
}

func TestValidPattern(t *testing.T) {
	for _, p := range []string{"nginx", "ghcr.io/kantor/*", "ghcr.io/a/b:1", "*.example.com/*/app"} {
		if err := ValidPattern(p); err != nil {
			t.Errorf("ValidPattern(%q) = %v", p, err)
		}
	}
	for _, p := range []string{"", "https://ghcr.io/a", "ghcr.io/A/b", "ghcr.io/a/[", "ghcr.io/a/b@sha256:" + hex64, "ghcr.io/a/b:", "a b"} {
		if err := ValidPattern(p); err == nil {
			t.Errorf("ValidPattern(%q) = nil; want error", p)
		}
	}
}
