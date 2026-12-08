package changelog

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseNotes_ReadsWhatRenderNotesWrites(t *testing.T) {
	releases := []Release{{Version: "v0.2.0", Entries: []Entry{
		{Kind: Added, Text: "Filter by author with `A`."},
		{Kind: Fixed, Text: "Cards no longer flicker."},
		{Kind: Fixed, Text: "Sorting keeps its direction."},
		{Kind: Removed, Text: "The old board."},
	}}}
	body, ok := RenderNotes(releases, "v0.2.0")
	require.True(t, ok)

	got := ParseNotes(body)

	assert.Equal(t, releases[0].Entries, got)
}

func TestParseNotes_SkipsWhatItDoesNotRecognise(t *testing.T) {
	body := "Release v1\n\n### Added\n- one\n\n### Mystery\n- two\nstray line\n### Fixed\n-\n- three\n"

	got := ParseNotes(body)

	assert.Equal(t, []Entry{{Kind: Added, Text: "one"}, {Kind: Fixed, Text: "three"}}, got)
}

func TestParseNotes_EmptyBody(t *testing.T) {
	assert.Empty(t, ParseNotes(""))
}

func TestRenderPlain_ListsEveryEntryUnderItsRelease(t *testing.T) {
	releases := []Release{
		{Version: "v0.3.0", Date: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), Entries: []Entry{
			{Kind: Added, Text: "A."}, {Kind: Fixed, Text: "B."},
		}},
		{Version: "v0.2.0", Entries: []Entry{{Kind: Changed, Text: "C."}}},
	}

	got := RenderPlain(releases, 0)

	assert.Equal(t, "v0.3.0 - 2026-03-03\n  Added: A.\n  Fixed: B.\n\nv0.2.0\n  Changed: C.", got)
}

func TestRenderPlain_CutsAtMaxLinesAndCountsWhatItLeftOut(t *testing.T) {
	releases := []Release{{Version: "v0.3.0", Entries: []Entry{
		{Kind: Added, Text: "A."}, {Kind: Added, Text: "B."}, {Kind: Fixed, Text: "C."}, {Kind: Fixed, Text: "D."},
	}}}

	got := RenderPlain(releases, 3)

	assert.Equal(t, "v0.3.0\n  Added: A.\n  … and 3 more changes", got)
}
