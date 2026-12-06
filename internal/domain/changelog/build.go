package changelog

import (
	"fmt"
	"sort"
	"time"
)

// Release is the entries shipped by one release tag, or the Unreleased bucket.
type Release struct {
	// Version is the release tag, e.g. "v0.21.0". Empty for the Unreleased bucket.
	Version string
	// Date is the tag's date; zero when unknown or unreleased.
	Date time.Time
	// Entries are ordered by kind, then by ID.
	Entries []Entry
}

// Unreleased reports whether r is the bucket of entries no tag contains yet.
func (r Release) Unreleased() bool { return r.Version == "" }

// Tags is what git knows about the entries, as plain data.
type Tags struct {
	// Containing maps an entry ID to the first release tag whose history contains
	// the commit that added the entry. An entry no tag contains has no key.
	Containing map[string]string
	// Dates maps a release tag to its date.
	Dates map[string]time.Time
}

// Build groups entries into releases, newest first, with the Unreleased bucket
// on top. An entry's pinned Version wins over tag containment; an entry merged
// without a release of its own rolls into the next tag because that is the first
// tag containing it.
func Build(entries []Entry, tags Tags) ([]Release, error) {
	grouped := make(map[string][]Entry)
	for _, e := range entries {
		v := e.Version
		if v == "" {
			v = tags.Containing[e.ID]
		}
		grouped[v] = append(grouped[v], e)
	}

	versions := make([]string, 0, len(grouped))
	parsed := make(map[string]version, len(grouped))
	for v := range grouped {
		versions = append(versions, v)
		if v == "" {
			continue
		}
		pv, err := parseVersion(v)
		if err != nil {
			return nil, fmt.Errorf("release tag: %w", err)
		}
		parsed[v] = pv
	}
	sort.Slice(versions, func(i, j int) bool {
		a, b := versions[i], versions[j]
		if a == "" || b == "" {
			return a == "" && b != ""
		}
		return parsed[b].less(parsed[a])
	})

	releases := make([]Release, 0, len(versions))
	for _, v := range versions {
		es := grouped[v]
		sort.Slice(es, func(i, j int) bool {
			if ri, rj := es[i].Kind.rank(), es[j].Kind.rank(); ri != rj {
				return ri < rj
			}
			return es[i].ID < es[j].ID
		})
		releases = append(releases, Release{Version: v, Date: tags.Dates[v], Entries: es})
	}
	return releases, nil
}
