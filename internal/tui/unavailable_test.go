package tui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

// --- registry: an action is turned off with a reason ---

func TestAction_DisableRecordsKindAndReason(t *testing.T) {
	a := Act("x", "do thing", PriorityCommon, CategoryAct)
	require.True(t, a.Enabled())
	_, off := a.Unavailable()
	require.False(t, off)

	a.Disable(UnavailableByConfig, "needs thing.setting")

	u, off := a.Unavailable()
	require.True(t, off)
	assert.Equal(t, UnavailableByConfig, u.Kind)
	assert.Equal(t, "needs thing.setting", u.Reason)
	assert.False(t, a.Enabled(), "a disabled action must not match keys")

	a.Enable()

	_, off = a.Unavailable()
	assert.False(t, off)
	assert.True(t, a.Enabled())
}

func TestAction_DisableWithoutReasonPanics(t *testing.T) {
	a := Act("x", "do thing", PriorityCommon, CategoryAct)

	assert.Panics(t, func() { a.Disable(UnavailableRightNow, "") })
}

// TestActionsAreOnlyTurnedOffWithAReason pins that the reason-less switch,
// promoted from key.Binding, is not called outside the registry: Disable is
// the only way to turn an action off.
func TestActionsAreOnlyTurnedOffWithAReason(t *testing.T) {
	setEnabled := regexp.MustCompile(`\.SetEnabled\(`)
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "keymap.go" {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		for i, line := range strings.Split(string(src), "\n") {
			assert.False(t, setEnabled.MatchString(line),
				"%s:%d: SetEnabled turns an action off without a reason — use Disable/Enable", f, i+1)
		}
	}
}

func TestHelpSections_ListUnavailableActionsWithTheirReason(t *testing.T) {
	var km struct{ On, Off Action }
	km.On = Act("a", "alpha", PriorityCommon, CategoryAct)
	km.Off = Act("b", "bravo", PriorityCommon, CategoryAct)
	km.Off.Disable(UnavailableByConfig, "needs bravo.setting")
	ctx := NewContext("unavail-help", "Unavail", &km)

	sections := helpSections([]*Context{ctx})

	require.Len(t, sections, 1)
	require.Len(t, sections[0].entries, 2)
	assert.Empty(t, sections[0].entries[0].unavailable)
	assert.Equal(t,
		helpEntry{key: "b", rawKey: "b", label: "bravo", unavailable: "needs bravo.setting"}, sections[0].entries[1])
}

func TestFooterAndHints_NeverListUnavailableActions(t *testing.T) {
	var km struct{ On, Off Action }
	km.On = Act("a", "alpha", PriorityCommon, CategoryAct)
	km.Off = Act("b", "bravo", PriorityCommon, CategoryAct)
	km.Off.Disable(UnavailableRightNow, "not now")
	ctx := NewContext("unavail-footer", "Unavail", &km)

	for _, it := range append(ctx.footerItems(), ctx.hintItems()...) {
		assert.NotEqual(t, "bravo", it.label)
	}
}

// --- root Model: key in, view and toast out ---

// unavailModel builds a board Model over cfg with the focused MR titled title.
func unavailModel(t *testing.T, cfg *config.Config, title string) Model {
	t.Helper()
	src := mocks.NewMockMergeRequestSource(t)
	m := New(context.Background(), cfg, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	m = next.(Model)
	mr := boardMR()
	mr.Title = title
	next, _ = m.Update(FetchResultMsg{MRs: []domain.MergeRequest{mr}})
	m = next.(Model)
	require.NotNil(t, m.focusedMR())
	return m
}

// screenAfter presses k, feeds the resulting messages back (so a toast is
// raised) and returns the plain-text screen.
func screenAfter(t *testing.T, m Model, k string) (Model, string) {
	t.Helper()
	m, cmd := press(t, m, keyPress(k))
	m, _ = settle(t, m, cmd)
	return m, ansi.Strip(m.View().Content)
}

func TestUnavailableKey_OffByConfig_ToastsTheMissingSetting(t *testing.T) {
	cases := []struct{ key, setting string }{
		{"S", settingBoardID},
		{"L", settingBoardID},
		{"tab", "current_user"},
		{"n", "notifications.teams.webhook_url"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			m := unavailModel(t, &config.Config{}, "feat(OD-1): change")
			k := tc.key
			if k == "tab" {
				m, cmd := press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
				m, _ = settle(t, m, cmd)
				assert.Contains(t, ansi.Strip(m.View().Content), tc.setting)
				return
			}

			_, screen := screenAfter(t, m, k)

			assert.Contains(t, screen, tc.setting)
		})
	}
}

func TestUnavailableKey_OffByConfig_DoesNotRunTheAction(t *testing.T) {
	m := unavailModel(t, &config.Config{}, "feat(OD-1): change")

	m, _ = screenAfter(t, m, "L")

	assert.False(t, m.loadOpen, "an unavailable action must not run")
}

func TestUnavailableKey_RightNow_ToastsWhy(t *testing.T) {
	cfg := &config.Config{Jira: config.Jira{InstanceURL: "https://jira.example.com"}}
	m := unavailModel(t, cfg, "chore: no ticket here")

	_, screen := screenAfter(t, m, "O")

	assert.Contains(t, screen, "no Jira ID")
}

func TestUnavailableKey_OpenTicketWithoutInstanceURL_NamesTheSetting(t *testing.T) {
	m := unavailModel(t, &config.Config{}, "feat(OD-1): change")

	_, screen := screenAfter(t, m, "O")

	assert.Contains(t, screen, "jira.instance_url")
}

func TestAvailableKey_RaisesNoToast(t *testing.T) {
	cfg := &config.Config{Jira: config.Jira{InstanceURL: "https://jira.example.com"}}
	m := unavailModel(t, cfg, "feat(OD-1): change")
	desk := fakeDesktop(t)

	_, screen := screenAfter(t, m, "O")

	assert.NotContains(t, screen, "no Jira ID")
	assert.NotContains(t, screen, "jira.instance_url")
	require.Len(t, desk.opened, 1, "an available action runs")
	assert.Contains(t, desk.opened[0], "OD-1")
}

func TestHelp_ShowsUnavailableActionsWithReason(t *testing.T) {
	m := uncapHelp(unavailModel(t, &config.Config{}, "feat(OD-1): change"))

	_, screen := screenAfter(t, m, "?")

	for _, want := range []string{"review load ·", "sprint filter ·", "open jira ·"} {
		assert.Contains(t, screen, want)
	}
	assert.Contains(t, helpRowText(t, m, "review load"), settingBoardID)
	assert.Contains(t, helpRowText(t, m, "open jira"), "jira.instance_url")
}

func TestFooter_NeverShowsUnavailableActions(t *testing.T) {
	m := unavailModel(t, &config.Config{}, "feat(OD-1): change")

	footer := ansi.Strip(m.footer.render(m.contextStack()))

	assert.NotContains(t, footer, "review load")
	assert.NotContains(t, footer, "sprint filter")
	assert.NotContains(t, footer, settingBoardID)
}

func TestStyles_HelpUnavailableIsDimmerThanHelpLabel(t *testing.T) {
	s := NewStyles(LoadThemeByName("default"), true)

	assert.NotEqual(t, s.HelpLabel.GetForeground(), s.HelpUnavailable.GetForeground())
}

// settingBoardID is the setting the sprint filter and review load need.
const settingBoardID = "jira.board_id"
