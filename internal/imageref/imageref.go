// Package imageref normalizes Docker image references and matches them
// against the server's allowlist patterns.
package imageref

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Ref is a normalized image reference: either Tag or Digest is set.
type Ref struct{ Registry, Repo, Tag, Digest string }

var (
	reRegistry = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?$`)
	reRepoSeg  = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*$`)
	reTag      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	reDigest   = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	reBareHash = regexp.MustCompile(`^sha256:[A-Za-z0-9]+$`)
)

const dockerHub = "docker.io"

// Parse normalizes raw into a Ref, or returns a user-facing error.
func Parse(raw string) (Ref, error) { return parse(raw, false) }

// parse with glob=true accepts '*' wildcards (allowlist patterns) and
// returns the pattern's parts with the same normalization as references.
func parse(raw string, glob bool) (Ref, error) {
	s := strings.TrimSpace(raw)
	bad := func(why string) (Ref, error) {
		return Ref{}, fmt.Errorf("Referensi image %q tidak valid: %s", s, why)
	}
	if s == "" {
		return bad("kosong")
	}
	if strings.Contains(s, "://") {
		return bad("jangan pakai awalan http:// atau https://")
	}
	if reBareHash.MatchString(s) {
		return bad("digest harus disertai nama repo, mis. ghcr.io/a/b@sha256:...")
	}
	var r Ref
	name := s
	if i := strings.Index(name, "@"); i >= 0 {
		name, r.Digest = name[:i], name[i+1:]
		if glob || !reDigest.MatchString(r.Digest) {
			return bad("digest harus berbentuk sha256:<64 hex>")
		}
	}
	// A tag is a ':' after the last '/', so a registry port is not mistaken for one.
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		if r.Digest != "" {
			return bad("pakai tag atau digest, jangan keduanya")
		}
		name, r.Tag = name[:i], name[i+1:]
		if r.Tag == "" {
			return bad("tag kosong")
		}
	}
	if name == "" {
		return bad("nama repo kosong")
	}
	parts := strings.Split(name, "/")
	if len(parts) > 1 && (strings.ContainsAny(parts[0], ".:") || parts[0] == "localhost") {
		r.Registry, parts = strings.ToLower(parts[0]), parts[1:]
	} else {
		r.Registry = dockerHub
	}
	if r.Registry == dockerHub && len(parts) == 1 {
		parts = []string{"library", parts[0]}
	}
	r.Repo = strings.Join(parts, "/")
	if r.Tag == "" && r.Digest == "" && !glob {
		r.Tag = "latest"
	}
	// '*' is replaced only for validation; the stored parts keep it.
	chk := func(v string) string {
		if glob {
			return strings.ReplaceAll(v, "*", "a")
		}
		return v
	}
	if !reRegistry.MatchString(chk(r.Registry)) {
		return bad("nama registry tidak valid")
	}
	for _, p := range parts {
		if !reRepoSeg.MatchString(chk(p)) {
			return bad("nama repo harus huruf kecil, angka, '.', '_' atau '-' per segmen")
		}
	}
	if r.Tag != "" && !reTag.MatchString(chk(r.Tag)) {
		return bad("tag tidak valid")
	}
	return r, nil
}

// Name is registry/repo.
func (r Ref) Name() string { return r.Registry + "/" + r.Repo }

// String is registry/repo:tag, or registry/repo@digest when pinned by digest.
func (r Ref) String() string {
	if r.Digest != "" {
		return r.Pinned(r.Digest)
	}
	return r.Name() + ":" + r.Tag
}

// Pinned is registry/repo@digest.
func (r Ref) Pinned(digest string) string { return r.Name() + "@" + digest }

// ValidPattern reports whether p is a usable allowlist pattern.
func ValidPattern(p string) error {
	if _, err := parse(p, true); err != nil {
		return errors.New(strings.Replace(err.Error(), "Referensi image", "Pola image", 1))
	}
	return nil
}

// Match reports whether r is allowed by any pattern. Patterns are normalized
// like references; '*' matches within one '/' segment only. A pattern without
// a tag matches every tag and digest; one with a tag matches only that tag.
func Match(patterns []string, r Ref) bool {
	rs := strings.Split(r.Name(), "/")
	for _, p := range patterns {
		pr, err := parse(p, true)
		if err != nil {
			continue
		}
		ps := strings.Split(pr.Name(), "/")
		if len(ps) != len(rs) {
			continue
		}
		ok := true
		for i := range ps {
			if m, _ := path.Match(ps[i], rs[i]); !m {
				ok = false
				break
			}
		}
		if ok && pr.Tag != "" {
			m, _ := path.Match(pr.Tag, r.Tag)
			ok = r.Digest == "" && m
		}
		if ok {
			return true
		}
	}
	return false
}
