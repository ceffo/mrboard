// Package changelog turns per-change entries into releases and renders them.
//
// An entry is one user-facing change, written by whoever opens the PR. A release
// is the set of entries first contained in one release tag. The package is pure:
// it has no filesystem, git or YAML dependency, so the generator command and the
// TUI can both build on it. See docs/adr/0018-changelog-entries.md.
package changelog

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Kind classifies an entry. Its order here is the order kinds appear in a release.
type Kind string

// The entry kinds.
const (
	Added   Kind = "added"
	Changed Kind = "changed"
	Fixed   Kind = "fixed"
	Faster  Kind = "faster"
	Removed Kind = "removed"
)

// Kinds lists every valid kind in display order.
func Kinds() []Kind {
	return []Kind{Added, Changed, Fixed, Faster, Removed}
}

// Valid reports whether k is one of the known kinds.
func (k Kind) Valid() bool { return k.rank() >= 0 }

// Title is the capitalised heading used for the kind in markdown.
func (k Kind) Title() string {
	s := string(k)
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (k Kind) rank() int {
	for i, known := range Kinds() {
		if k == known {
			return i
		}
	}
	return -1
}

// Entry is one user-facing change.
type Entry struct {
	// ID identifies the entry; it is the entry file's name without its extension.
	ID   string
	Kind Kind
	// Text is one sentence describing the change to a user.
	Text string
	// Keys are the key labels the entry introduces, if any.
	Keys []string
	// Version pins the entry to a release, overriding tag containment.
	Version string
}

// Validate reports why e cannot be part of a changelog, or nil.
func (e Entry) Validate() error {
	if !e.Kind.Valid() {
		return fmt.Errorf("unknown kind %q (want one of %s)", string(e.Kind), kindList())
	}
	if strings.TrimSpace(e.Text) == "" {
		return fmt.Errorf("text is empty")
	}
	if e.Version != "" {
		if _, err := parseVersion(e.Version); err != nil {
			return fmt.Errorf("version: %w", err)
		}
	}
	return nil
}

func kindList() string {
	names := make([]string, 0, len(Kinds()))
	for _, k := range Kinds() {
		names = append(names, string(k))
	}
	return strings.Join(names, ", ")
}

var versionPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

type version [3]int

func parseVersion(s string) (version, error) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return version{}, fmt.Errorf("%q is not a release version like v1.2.3", s)
	}
	var v version
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, fmt.Errorf("%q is not a release version like v1.2.3: %w", s, err)
		}
		v[i] = n
	}
	return v, nil
}

func (v version) less(o version) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}
