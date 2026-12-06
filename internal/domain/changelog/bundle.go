package changelog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ParseJSON reads the form RenderJSON writes: the changelog a binary bundles.
// Empty input is an empty changelog, which is what a build that generated no
// bundle carries. Entry IDs are not part of the form, so parsed entries have none.
func ParseJSON(data []byte) ([]Release, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var in bundle
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("changelog bundle: %w", err)
	}
	releases := make([]Release, 0, len(in.Releases))
	for _, rj := range in.Releases {
		r := Release{Version: rj.Version, Entries: make([]Entry, 0, len(rj.Entries))}
		if rj.Date != "" {
			d, err := time.Parse(dateLayout, rj.Date)
			if err != nil {
				return nil, fmt.Errorf("changelog bundle: release %q: date: %w", rj.Version, err)
			}
			r.Date = d
		}
		for _, ej := range rj.Entries {
			e := Entry{Kind: ej.Kind, Text: ej.Text, Keys: ej.Keys}
			if err := e.Validate(); err != nil {
				return nil, fmt.Errorf("changelog bundle: release %q: %w", rj.Version, err)
			}
			r.Entries = append(r.Entries, e)
		}
		releases = append(releases, r)
	}
	return releases, nil
}

// NormalizeVersion returns the release tag form ("v1.2.3") of a build version
// and whether the build is a plain release at all. goreleaser stamps the version
// without its "v"; a build between tags ("v1.2.3-4-gabc"), a dirty one or "dev"
// is not a release.
func NormalizeVersion(s string) (string, bool) {
	v := "v" + strings.TrimPrefix(s, "v")
	if _, err := parseVersion(v); err != nil {
		return "", false
	}
	return v, true
}

// CompareVersions orders two release tags numerically, so v0.10.0 is above
// v0.9.0: negative when a is older than b, positive when newer, zero when equal.
// A string that is not a release tag, the empty one included, is older than
// every release.
func CompareVersions(a, b string) int {
	va, errA := parseVersion(a)
	vb, errB := parseVersion(b)
	switch {
	case errA != nil && errB != nil:
		return 0
	case errA != nil:
		return -1
	case errB != nil:
		return 1
	case va.less(vb):
		return -1
	case vb.less(va):
		return 1
	}
	return 0
}
