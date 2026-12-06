package changelogadpt_test

import (
	"os"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/adapters/changelogadpt"
	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func TestParseEntry_ReadsEveryField(t *testing.T) {
	src := "kind: added\n" +
		"text: Filter the board by author (`A`) or Jira ID (`I`).\n" +
		"keys: [A, I]\n" +
		"version: v0.21.0\n"

	got, err := changelogadpt.ParseEntry("feat-filters.yml", []byte(src))

	require.NoError(t, err)
	assert.Equal(t, changelog.Entry{
		ID:      "feat-filters",
		Kind:    changelog.Added,
		Text:    "Filter the board by author (`A`) or Jira ID (`I`).",
		Keys:    []string{"A", "I"},
		Version: "v0.21.0",
	}, got)
}

func TestParseEntry_TrimsTheTextBlock(t *testing.T) {
	src := "kind: fixed\ntext: |\n  Cards no longer flicker.\n"

	got, err := changelogadpt.ParseEntry("fix-flicker.yml", []byte(src))

	require.NoError(t, err)
	assert.Equal(t, "Cards no longer flicker.", got.Text)
}

func TestParseEntry_InvalidEntriesNameTheFile(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		wantErr string
	}{
		{"bad kind", "kind: improved\ntext: x\n", `unknown kind "improved"`},
		{"missing kind", "text: x\n", errUnknownKind},
		{"empty text", "kind: added\ntext: \"\"\n", "text is empty"},
		{"missing text", "kind: added\n", "text is empty"},
		{"bad version", "kind: added\ntext: x\nversion: 0.21\n", "version"},
		{"unknown field", "kind: added\ntext: x\nkeyz: [A]\n", "keyz"},
		{"not yaml", "kind: [\n", "changes/broken.yml"},
		{"empty file", "", errUnknownKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := changelogadpt.ParseEntry("changes/broken.yml", []byte(tt.src))

			require.Error(t, err)
			assert.Contains(t, err.Error(), "changes/broken.yml")
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestLoadEntries_ReadsYamlFilesAndIgnoresTheRest(t *testing.T) {
	fsys := fstest.MapFS{
		"changes/b.yml":     {Data: []byte("kind: fixed\ntext: Second.\n")},
		"changes/a.yml":     {Data: []byte("kind: added\ntext: First.\n")},
		"changes/README.md": {Data: []byte("# not an entry")},
	}

	got, err := changelogadpt.LoadEntries(fsys, "changes")

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "a", got[0].ID)
	assert.Equal(t, "b", got[1].ID)
}

func TestLoadEntries_AnInvalidFileFailsTheWholeLoad(t *testing.T) {
	fsys := fstest.MapFS{
		"changes/ok.yml":  {Data: []byte("kind: added\ntext: Fine.\n")},
		"changes/bad.yml": {Data: []byte("kind: nope\ntext: x\n")},
	}

	_, err := changelogadpt.LoadEntries(fsys, "changes")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "changes/bad.yml")
}

func TestLoadEntries_MissingDirectoryIsAnError(t *testing.T) {
	_, err := changelogadpt.LoadEntries(fstest.MapFS{}, "changes")

	require.Error(t, err)
}

const errUnknownKind = "unknown kind"

// The release workflow builds its notes from the real entry directory, so an
// invalid entry has to fail the PR that adds it, not the release that ships it.
func TestRepositoryEntriesAreValid(t *testing.T) {
	entries, err := changelogadpt.LoadEntries(os.DirFS("../../.."), "changes")

	require.NoError(t, err)
	assert.NotEmpty(t, entries)
	_, err = changelog.Build(entries, changelog.Tags{})
	assert.NoError(t, err)
}
