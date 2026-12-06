package changelog_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func entry(id string, kind changelog.Kind, text string) changelog.Entry {
	return changelog.Entry{ID: id, Kind: kind, Text: text}
}

func versions(rs []changelog.Release) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		if r.Unreleased() {
			out = append(out, "unreleased")
			continue
		}
		out = append(out, r.Version)
	}
	return out
}

func ids(r changelog.Release) []string {
	out := make([]string, 0, len(r.Entries))
	for _, e := range r.Entries {
		out = append(out, e.ID)
	}
	return out
}

func TestBuild_GroupsEntriesByContainingTagNewestFirst(t *testing.T) {
	entries := []changelog.Entry{
		entry("a", changelog.Added, "first"),
		entry("b", changelog.Fixed, "second"),
		entry("c", changelog.Changed, "third"),
	}
	tags := changelog.Tags{
		Containing: map[string]string{"a": v020, "b": v0100, "c": v0100},
		Dates:      map[string]time.Time{v020: day("2026-01-01"), v0100: day("2026-02-01")},
	}

	got, err := changelog.Build(entries, tags)

	require.NoError(t, err)
	// v0.10.0 sorts above v0.2.0: ordering is by version number, not by string.
	assert.Equal(t, []string{v0100, v020}, versions(got))
	assert.Equal(t, day("2026-02-01"), got[0].Date)
	assert.ElementsMatch(t, []string{"b", "c"}, ids(got[0]))
	assert.Equal(t, []string{"a"}, ids(got[1]))
}

func TestBuild_EntriesNoTagContainsGoUnderUnreleasedFirst(t *testing.T) {
	entries := []changelog.Entry{
		entry("shipped", changelog.Added, "in a tag"),
		entry("pending", changelog.Added, "not yet tagged"),
	}
	tags := changelog.Tags{
		Containing: map[string]string{"shipped": v010},
		Dates:      map[string]time.Time{v010: day("2026-01-01")},
	}

	got, err := changelog.Build(entries, tags)

	require.NoError(t, err)
	assert.Equal(t, []string{"unreleased", v010}, versions(got))
	assert.Equal(t, []string{"pending"}, ids(got[0]))
	assert.True(t, got[0].Date.IsZero())
}

func TestBuild_PinnedVersionOverridesContainment(t *testing.T) {
	pinned := entry("backfill", changelog.Fixed, "old fix")
	pinned.Version = v0210
	entries := []changelog.Entry{pinned, entry("new", changelog.Added, "new thing")}
	tags := changelog.Tags{
		// Both entries were added by the backfill commit, which v0.30.0 contains.
		Containing: map[string]string{"backfill": v0300, "new": v0300},
		Dates: map[string]time.Time{
			v0210: day("2026-03-01"),
			v0300: day("2026-06-01"),
		},
	}

	got, err := changelog.Build(entries, tags)

	require.NoError(t, err)
	assert.Equal(t, []string{v0300, v0210}, versions(got))
	assert.Equal(t, []string{"backfill"}, ids(got[1]))
	assert.Equal(t, day("2026-03-01"), got[1].Date)
}

func TestBuild_PinnedVersionWithoutATagStillFormsARelease(t *testing.T) {
	pinned := entry("p", changelog.Added, "pinned ahead of its tag")
	pinned.Version = "v0.5.0"

	got, err := changelog.Build([]changelog.Entry{pinned}, changelog.Tags{})

	require.NoError(t, err)
	assert.Equal(t, []string{"v0.5.0"}, versions(got))
	assert.True(t, got[0].Date.IsZero())
}

func TestBuild_SkipReleaseEntriesRollIntoTheNextTag(t *testing.T) {
	// Three PRs of one epic: the first two merged under [skip release], so no tag
	// was cut at their commits. The first tag containing each is the same later one.
	entries := []changelog.Entry{
		entry("epic-1", changelog.Added, "part one"),
		entry("epic-2", changelog.Added, "part two"),
		entry("epic-3", changelog.Added, "part three"),
		entry("before", changelog.Fixed, "an earlier fix"),
	}
	tags := changelog.Tags{
		Containing: map[string]string{
			"before": v100,
			"epic-1": v110, "epic-2": v110, "epic-3": v110,
		},
		Dates: map[string]time.Time{v100: day("2026-01-01"), v110: day("2026-01-09")},
	}

	got, err := changelog.Build(entries, tags)

	require.NoError(t, err)
	assert.Equal(t, []string{v110, v100}, versions(got))
	assert.Equal(t, []string{"epic-1", "epic-2", "epic-3"}, ids(got[0]))
}

func TestBuild_OrdersEntriesByKindThenID(t *testing.T) {
	entries := []changelog.Entry{
		entry("z-removed", changelog.Removed, "r"),
		entry("b-fixed", changelog.Fixed, "f2"),
		entry("a-fixed", changelog.Fixed, "f1"),
		entry("m-added", changelog.Added, "a"),
		entry("n-faster", changelog.Faster, "s"),
		entry("o-changed", changelog.Changed, "c"),
	}
	tags := changelog.Tags{Containing: map[string]string{}}

	got, err := changelog.Build(entries, tags)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t,
		[]string{"m-added", "o-changed", "a-fixed", "b-fixed", "n-faster", "z-removed"},
		ids(got[0]))
}

func TestBuild_IsIndependentOfInputOrder(t *testing.T) {
	a := entry("a", changelog.Added, "one")
	b := entry("b", changelog.Added, "two")
	tags := changelog.Tags{Containing: map[string]string{"a": v010, "b": v010}}

	first, err := changelog.Build([]changelog.Entry{a, b}, tags)
	require.NoError(t, err)
	second, err := changelog.Build([]changelog.Entry{b, a}, tags)
	require.NoError(t, err)

	assert.Equal(t, first, second)
}

func TestBuild_NoEntriesYieldsNoReleases(t *testing.T) {
	got, err := changelog.Build(nil, changelog.Tags{})

	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestBuild_RejectsAMalformedTagVersion(t *testing.T) {
	entries := []changelog.Entry{entry("a", changelog.Added, "x")}
	tags := changelog.Tags{Containing: map[string]string{"a": "nightly"}}

	_, err := changelog.Build(entries, tags)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "nightly")
}
