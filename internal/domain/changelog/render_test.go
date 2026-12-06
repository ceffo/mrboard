package changelog_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func sampleReleases() []changelog.Release {
	return []changelog.Release{
		{
			Entries: []changelog.Entry{
				{ID: "p", Kind: changelog.Added, Text: "Not shipped yet."},
			},
		},
		{
			Version: v020,
			Date:    time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			Entries: []changelog.Entry{
				{ID: "a", Kind: changelog.Added, Text: "Filter by author (`A`).", Keys: []string{"A"}},
				{ID: "b", Kind: changelog.Fixed, Text: "Cards no longer flicker."},
				{ID: "c", Kind: changelog.Fixed, Text: "Reviewer state is read correctly."},
			},
		},
		{
			Version: v010,
			Entries: []changelog.Entry{
				{ID: "d", Kind: changelog.Removed, Text: "The old board."},
			},
		},
	}
}

func TestRenderNotes_GroupsOneReleaseByKind(t *testing.T) {
	got, ok := changelog.RenderNotes(sampleReleases(), v020)

	require.True(t, ok)
	want := "### Added\n" +
		"- Filter by author (`A`).\n" +
		"\n" +
		"### Fixed\n" +
		"- Cards no longer flicker.\n" +
		"- Reviewer state is read correctly.\n"
	assert.Equal(t, want, got)
}

func TestRenderNotes_UnknownVersionIsNotFound(t *testing.T) {
	got, ok := changelog.RenderNotes(sampleReleases(), "v9.9.9")

	assert.False(t, ok)
	assert.Empty(t, got)
}

func TestRenderChangelog_ListsEveryReleaseNewestFirst(t *testing.T) {
	got := changelog.RenderChangelog(sampleReleases())

	want := "# Changelog\n" +
		"\n" +
		"## Unreleased\n" +
		"\n" +
		"### Added\n" +
		"- Not shipped yet.\n" +
		"\n" +
		"## v0.2.0 - 2026-02-01\n" +
		"\n" +
		"### Added\n" +
		"- Filter by author (`A`).\n" +
		"\n" +
		"### Fixed\n" +
		"- Cards no longer flicker.\n" +
		"- Reviewer state is read correctly.\n" +
		"\n" +
		"## v0.1.0\n" +
		"\n" +
		"### Removed\n" +
		"- The old board.\n"
	assert.Equal(t, want, got)
}

func TestRenderChangelog_WithNoReleasesSaysSo(t *testing.T) {
	assert.Equal(t, "# Changelog\n\nNo changes recorded yet.\n", changelog.RenderChangelog(nil))
}

func TestRenderJSON_HasAStableShape(t *testing.T) {
	got, err := changelog.RenderJSON(sampleReleases())

	require.NoError(t, err)
	want := `{
  "releases": [
    {
      "unreleased": true,
      "entries": [
        {
          "kind": "added",
          "text": "Not shipped yet."
        }
      ]
    },
    {
      "version": "v0.2.0",
      "date": "2026-02-01",
      "entries": [
        {
          "kind": "added",
          "text": "Filter by author (` + "`A`" + `).",
          "keys": [
            "A"
          ]
        },
        {
          "kind": "fixed",
          "text": "Cards no longer flicker."
        },
        {
          "kind": "fixed",
          "text": "Reviewer state is read correctly."
        }
      ]
    },
    {
      "version": "v0.1.0",
      "entries": [
        {
          "kind": "removed",
          "text": "The old board."
        }
      ]
    }
  ]
}
`
	assert.Equal(t, want, string(got))
}

func TestRenderJSON_WithNoReleasesIsAnEmptyList(t *testing.T) {
	got, err := changelog.RenderJSON(nil)

	require.NoError(t, err)
	assert.JSONEq(t, `{"releases": []}`, string(got))
}

func TestEntryValidate(t *testing.T) {
	tests := []struct {
		name    string
		entry   changelog.Entry
		wantErr string
	}{
		{"valid", changelog.Entry{Kind: changelog.Added, Text: "x"}, ""},
		{"valid pinned", changelog.Entry{Kind: changelog.Fixed, Text: "x", Version: v0210}, ""},
		{"unknown kind", changelog.Entry{Kind: "improved", Text: "x"}, `unknown kind "improved"`},
		{"missing kind", changelog.Entry{Text: "x"}, "unknown kind"},
		{"empty text", changelog.Entry{Kind: changelog.Added}, "text is empty"},
		{"blank text", changelog.Entry{Kind: changelog.Added, Text: "  \n"}, "text is empty"},
		{"bad version", changelog.Entry{Kind: changelog.Added, Text: "x", Version: "0.21"}, "version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.entry.Validate()
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}
