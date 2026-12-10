package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
)

// The sprint quick filter survives a restart, as the "me" view does.
func TestSprintFilter_SurvivesARestart(t *testing.T) {
	h := newLoadHarness(t, domain.DefaultAppState())
	require.True(t, h.m.keys.Sprint.Enabled(), "the load fixture configures a ticket board")

	h.press("S")

	require.True(t, h.store.state.SprintFilter, "toggling the sprint filter saves it")
	restarted := newLoadHarness(t, h.store.state)
	assert.True(t, restarted.m.sprintFilterActive)
	assert.True(t, restarted.m.headerFilterState().Sprint)

	restarted.press("S")
	assert.False(t, restarted.store.state.SprintFilter, "turning it off saves that too")
}

func TestViewMine_SurvivesARestart(t *testing.T) {
	h := newLoadHarness(t, domain.DefaultAppState())

	h.send(tea.KeyPressMsg{Code: tea.KeyTab})

	require.Equal(t, domain.ViewMine, h.store.state.ViewMode)
	restarted := newLoadHarness(t, h.store.state)
	assert.True(t, restarted.m.headerFilterState().Mine)
}

// A state file written before the setting existed lists assigned MRs.
func TestAssignedMRs_OnByDefault(t *testing.T) {
	h := newLoadHarness(t, domain.AppState{})

	assert.True(t, h.m.fetchScope().IncludeAssignedMRs)
}

func TestAssignedMRs_TurningItOffSavesAndRefetches(t *testing.T) {
	h := newLoadHarness(t, domain.DefaultAppState())
	before := len(h.src.calls())

	cmd := h.send(SettingsAppliedMsg{IncludeAssignedMRs: false, SortField: "repo_iid", ThemeMode: themeModeAuto})

	assert.True(t, h.store.state.ExcludeAssignedMRs)
	assert.False(t, h.m.fetchScope().IncludeAssignedMRs)
	require.NotNil(t, cmd, "dropping the assigned MRs needs a fetch")
	assert.True(t, h.m.isRefreshing)
	assert.Equal(t, before, len(h.src.calls()), "the fetch is a command, not run inline")
}

func TestSettingsWidget_GeneralTogglesAssignedMRsOnTheSecondRow(t *testing.T) {
	w := newTestSettingsWidget()
	w.SetSize(120, 40)
	require.True(t, w.buildApplied().IncludeAssignedMRs)

	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Text: " ", Code: ' '}} {
		updated, _ := w.Update(k)
		w = updated.(settingsWidget) //nolint:forcetypeassert
	}

	applied := w.buildApplied()
	assert.False(t, applied.IncludeAssignedMRs)
	assert.False(t, applied.IncludeReviewerMRs, "the reviewer row is left alone")
	assert.Contains(t, w.render(), "Include MRs assigned to me in any project")
}
