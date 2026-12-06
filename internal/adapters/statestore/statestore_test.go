package statestore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
)

func TestYAMLStore_SaveLoad_RoundTripsExclusionFilter(t *testing.T) {
	store, err := New(Config{Dir: t.TempDir()})
	require.NoError(t, err)

	want := domain.AppState{
		SortField: "repo_iid",
		ViewMode:  domain.ViewAll,
		ThemeMode: "auto",
		Filter: domain.FilterCriteria{
			ExcludedAssignees: []string{"bob"},
			ExcludeTicketless: true,
		},
	}
	require.NoError(t, store.Save(want))

	got, err := store.Load()
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// TestYAMLStore_Load_PreUpgradeInclusionFilterResetsToShowAll covers the
// migration off the old inclusion-based Filters tab: a state.yaml written by
// that version uses the same keys under different names, so it must load
// cleanly with the MR filter reset to "show all" rather than being
// reinterpreted as its own opposite (see domain.FilterCriteria).
func TestYAMLStore_Load_PreUpgradeInclusionFilterResetsToShowAll(t *testing.T) {
	dir := t.TempDir()
	legacy := "sort_field: repo_iid\n" +
		"view_mode: 0\n" +
		"filter:\n" +
		"  assignees: [alice]\n" +
		"  reviewers: [bob]\n" +
		"  ticket_keys: [OD-100]\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.yaml"), []byte(legacy), 0o600))

	store, err := New(Config{Dir: dir})
	require.NoError(t, err)

	got, err := store.Load()
	require.NoError(t, err)
	assert.Equal(t, "repo_iid", got.SortField, "unrelated fields still load")
	assert.Equal(t, domain.FilterCriteria{}, got.Filter, "the pre-upgrade filter resets to show-all")
}

func TestYAMLStore_Load_AbsentFileReturnsDefaultState(t *testing.T) {
	store, err := New(Config{Dir: t.TempDir()})
	require.NoError(t, err)

	got, err := store.Load()
	require.NoError(t, err)
	want := domain.DefaultAppState()
	want.Fresh = true
	assert.Equal(t, want, got)
}

func TestYAMLStore_SaveLoad_RoundTripsLoadViewSettings(t *testing.T) {
	dir := t.TempDir()
	store, err := New(Config{Dir: dir})
	require.NoError(t, err)

	want := domain.DefaultAppState()
	want.LoadGroup, want.LoadSort, want.LoadRemaining = "jira", "person", true
	require.NoError(t, store.Save(want))

	got, err := store.Load()
	require.NoError(t, err)
	assert.Equal(t, want, got)
	raw, err := os.ReadFile(filepath.Join(dir, "state.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(raw), "load_group: jira")
	assert.Contains(t, string(raw), "load_sort: person")
	assert.Contains(t, string(raw), "load_remaining: true")
}

func TestYAMLStore_SaveLoad_RoundTripsPerViewColumnVisibility(t *testing.T) {
	store, err := New(Config{Dir: t.TempDir()})
	require.NoError(t, err)

	want := domain.DefaultAppState()
	want.Filter.Phases = map[domain.MRPhase]bool{domain.PhaseDraft: false, domain.PhaseReadyToMerge: true}
	want.Filter.Lanes = map[domain.Lane]bool{domain.LaneWorking: false, domain.LaneReviewing: true}
	require.NoError(t, store.Save(want))

	got, err := store.Load()

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// A state.yaml written before the point of view had its own column visibility
// loads with every lane shown.
func TestYAMLStore_Load_FileWithoutLanesStillLoads(t *testing.T) {
	dir := t.TempDir()
	old := "sort_field: age\nfilter:\n  phases:\n    0: false\n    1: true\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.yaml"), []byte(old), 0o600))
	store, err := New(Config{Dir: dir})
	require.NoError(t, err)

	got, err := store.Load()

	require.NoError(t, err)
	assert.Equal(t, map[domain.MRPhase]bool{domain.PhaseDraft: false, domain.PhaseNeedsReview: true}, got.Filter.Phases)
	assert.Empty(t, got.Filter.Lanes)
}

// A state.yaml written before the load view existed loads with the view's
// settings empty, which the TUI reads as its defaults.
func TestYAMLStore_Load_FileWithoutLoadViewSettingsStillLoads(t *testing.T) {
	dir := t.TempDir()
	old := "sort_field: age\nsort_desc: true\nview_mode: 1\ntheme_name: nord\ntheme_mode: dark\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.yaml"), []byte(old), 0o600))
	store, err := New(Config{Dir: dir})
	require.NoError(t, err)

	got, err := store.Load()

	require.NoError(t, err)
	assert.Equal(t, "age", got.SortField)
	assert.Empty(t, got.LoadGroup)
	assert.Empty(t, got.LoadSort)
	assert.False(t, got.LoadRemaining)
}

func TestYAMLStore_SaveLoad_RoundTripsLastSeenVersion(t *testing.T) {
	store, err := New(Config{Dir: t.TempDir()})
	require.NoError(t, err)
	want := domain.DefaultAppState()
	want.LastSeenVersion = "v0.38.0"
	require.NoError(t, store.Save(want))

	got, err := store.Load()

	require.NoError(t, err)
	assert.Equal(t, "v0.38.0", got.LastSeenVersion)
	assert.False(t, got.Fresh, "a state that was saved is not a fresh install")
}

func TestYAMLStore_Load_AFileWrittenBeforeLastSeenVersionStillLoads(t *testing.T) {
	dir := t.TempDir()
	old := "sort_field: age\nsort_desc: true\ntheme_mode: dark\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.yaml"), []byte(old), 0o600))
	store, err := New(Config{Dir: dir})
	require.NoError(t, err)

	got, err := store.Load()

	require.NoError(t, err)
	assert.Equal(t, "age", got.SortField)
	assert.Empty(t, got.LastSeenVersion)
	assert.False(t, got.Fresh, "an existing file is an upgrade, not a fresh install")
}

func TestYAMLStore_Load_NoFileIsAFreshInstall(t *testing.T) {
	store, err := New(Config{Dir: t.TempDir()})
	require.NoError(t, err)

	got, err := store.Load()

	require.NoError(t, err)
	assert.True(t, got.Fresh)
}

func TestYAMLStore_Save_NeverWritesTheFreshFlag(t *testing.T) {
	dir := t.TempDir()
	store, err := New(Config{Dir: dir})
	require.NoError(t, err)
	st := domain.DefaultAppState()
	st.Fresh = true
	require.NoError(t, store.Save(st))

	data, err := os.ReadFile(filepath.Join(dir, "state.yaml"))

	require.NoError(t, err)
	assert.NotContains(t, string(data), "fresh")
}
