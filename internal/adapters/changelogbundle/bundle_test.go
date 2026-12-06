package changelogbundle

import (
	"os"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/adapters/changelogadpt"
	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func TestLoad_ReadsTheGeneratorsOutputFromTheEmbeddedFile(t *testing.T) {
	fsys := fstest.MapFS{
		fileName: {Data: []byte(`{"releases":[{"version":"v1.2.3","entries":[{"kind":"added","text":"A thing."}]}]}`)},
	}

	got, err := load(fsys)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "v1.2.3", got[0].Version)
	assert.Equal(t, "A thing.", got[0].Entries[0].Text)
}

func TestLoad_ABuildThatGeneratedNothingHasAnEmptyChangelog(t *testing.T) {
	got, err := load(fstest.MapFS{})

	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestLoad_ReportsAnUnreadableBundle(t *testing.T) {
	_, err := load(fstest.MapFS{fileName: {Data: []byte("{")}})

	assert.Error(t, err)
}

// The repository's own entries are what the build bundles: whatever the
// generator prints for them, the loader must read back unchanged.
func TestLoad_RoundTripsTheRepositorysOwnEntries(t *testing.T) {
	entries, err := changelogadpt.LoadEntries(os.DirFS("../../.."), "changes")
	require.NoError(t, err)
	releases, err := changelog.Build(entries, changelog.Tags{})
	require.NoError(t, err)
	require.NotEmpty(t, releases)
	data, err := changelog.RenderJSON(releases)
	require.NoError(t, err)

	got, err := load(fstest.MapFS{fileName: {Data: data}})

	require.NoError(t, err)
	require.Len(t, got, len(releases))
	for i := range releases {
		assert.Equal(t, releases[i].Version, got[i].Version)
		require.Len(t, got[i].Entries, len(releases[i].Entries))
		for j, e := range releases[i].Entries {
			assert.Equal(t, e.Kind, got[i].Entries[j].Kind)
			assert.Equal(t, e.Text, got[i].Entries[j].Text)
			assert.Equal(t, e.Keys, got[i].Entries[j].Keys)
		}
	}
}
