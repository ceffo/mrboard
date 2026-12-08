package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

const (
	menuMRURL         = "https://gitlab.example.com/org/repo/-/merge_requests/10"
	menuJiraURL       = "https://jira.example.com"
	menuLabelOpenJira = "open jira"
	menuCmdName       = "code review"
)

// menuModel builds a board Model over cfg whose focused MR carries a web URL
// and a ticket ID, with a screen big enough to render the menu.
func menuModel(t *testing.T, cfg *config.Config) Model {
	t.Helper()
	src := mocks.NewMockMergeRequestSource(t)
	m := New(context.Background(), cfg, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m = next.(Model)
	mr := boardMR()
	mr.WebURL = menuMRURL
	next, _ = m.Update(FetchResultMsg{MRs: []domain.MergeRequest{mr}})
	m = next.(Model)
	require.NotNil(t, m.focusedMR())
	return m
}

// withTicketURL is a config where the open-jira action is available for boardMR.
func withTicketURL() *config.Config {
	return &config.Config{Jira: config.Jira{InstanceURL: menuJiraURL}}
}

func plainScreen(m Model) string { return ansi.Strip(m.View().Content) }

// pressAndRun presses k and delivers the messages it produces, which for the
// actions menu is the runActionMsg that dispatches the chosen action. It
// returns the model and the cmd that dispatch produced, still unrun.
func pressAndRun(t *testing.T, m Model, k string) (Model, tea.Cmd) {
	t.Helper()
	m, cmd := press(t, m, keyPress(k))
	var follow []tea.Cmd
	for _, msg := range flatten(cmd) {
		next, c := m.Update(msg)
		m = next.(Model)
		follow = append(follow, c)
	}
	return m, tea.Batch(follow...)
}

// openMenu presses space and requires the menu to be open.
func openMenu(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, keyPress("space"))
	require.NotNil(t, m.actionsMenu, "space must open the actions menu")
	return m
}

func TestActionsMenu_SpaceOpensItOnTheBoard(t *testing.T) {
	m := menuModel(t, withTicketURL())

	m = openMenu(t, m)

	screen := plainScreen(m)
	assert.Contains(t, screen, "Actions")
	assert.Contains(t, screen, "!10", "the menu names the MR it acts on")
	assert.Contains(t, m.contextStack(), ActionsMenuCtx)
}

func TestActionsMenu_RowsShowGroupKeyAndLabel(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))

	screen := plainScreen(m)

	for _, want := range []string{
		"open", "o", labelOpenMR, labelDiff, "copy URL", menuLabelOpenJira,
		"review", "reviewers", "notify", "undraft",
		"filter", "filter by Jira ID", "filter by author",
	} {
		assert.Contains(t, screen, want)
	}
	assert.NotContains(t, screen, "commands", "no configured commands, no group")
}

func TestActionsMenu_RowsComeFromTheRegistry(t *testing.T) {
	m := menuModel(t, withTicketURL())
	want := 0
	for _, ctx := range m.baseStack() {
		for _, a := range ctx.actions {
			if a.Menu != MenuNone {
				want++
			}
		}
	}
	require.Positive(t, want)

	rows := menuRows(m.baseStack())

	assert.Len(t, rows, want, "every menu action is a row and nothing else is")
}

func TestActionsMenu_DirectKeyRunsTheActionAndClosesTheMenu(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "o")
	m, _ = settle(t, m, cmd)

	assert.Nil(t, m.actionsMenu, "running an action closes the menu")
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

func TestActionsMenu_DirectKeyRunsTheActionsOwnImplementation(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))

	m, _ = pressAndRun(t, m, "d")

	assert.Nil(t, m.actionsMenu)
	assert.Equal(t, overlayKindDiffView, m.overlay.active(), "the menu runs the board's own diff action")
}

func TestActionsMenu_CopyRunsThroughTheDesktopSeam(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "c")
	_, _ = settle(t, m, cmd)

	assert.Equal(t, []string{menuMRURL}, desk.copied)
}

func TestActionsMenu_EnterRunsTheHighlightedRow(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	desk := fakeDesktop(t)
	first := menuRows(m.baseStack())[0]
	require.Equal(t, labelOpenMR, first.label, "the first row is the highlighted one")

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.Nil(t, m.actionsMenu)
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

func TestActionsMenu_ArrowsMoveTheHighlight(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	rows := menuRows(m.baseStack())
	require.GreaterOrEqual(t, len(rows), 3)
	desk := fakeDesktop(t)

	m, _ = press(t, m, keyPress("down"))
	m, _ = press(t, m, keyPress("down"))
	m, _ = press(t, m, keyPress("up"))
	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	// One row down from the first: that row's action ran, and not the first.
	require.Equal(t, "copy URL", rows[1].label)
	assert.Nil(t, m.actionsMenu)
	assert.Equal(t, []string{menuMRURL}, desk.copied)
	assert.Empty(t, desk.opened)
}

func TestActionsMenu_JKMoveTheHighlightLikeTheArrows(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	rows := menuRows(m.baseStack())
	require.GreaterOrEqual(t, len(rows), 3)
	desk := fakeDesktop(t)

	m, _ = press(t, m, keyPress("j"))
	m, _ = press(t, m, keyPress("j"))
	m, _ = press(t, m, keyPress("k"))
	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	require.Equal(t, "copy URL", rows[1].label)
	assert.Nil(t, m.actionsMenu)
	assert.Equal(t, []string{menuMRURL}, desk.copied)
}

func TestActionsMenu_HighlightStopsAtTheEnds(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	desk := fakeDesktop(t)

	m, _ = press(t, m, keyPress("up"))
	m, cmd := pressAndRun(t, m, "enter")
	_, _ = settle(t, m, cmd)

	assert.Equal(t, []string{menuMRURL}, desk.opened, "up on the first row stays on it")
}

func TestActionsMenu_SpaceAndEscCloseIt(t *testing.T) {
	for _, k := range []string{"space", keyEsc} {
		t.Run(k, func(t *testing.T) {
			m := openMenu(t, menuModel(t, withTicketURL()))
			desk := fakeDesktop(t)

			m, cmd := press(t, m, keyPress(k))
			m, _ = settle(t, m, cmd)

			assert.Nil(t, m.actionsMenu)
			assert.NotContains(t, plainScreen(m), "Actions")
			assert.Empty(t, desk.opened, "closing runs nothing")
			assert.Equal(t, overlayKindNone, m.overlay.active())
		})
	}
}

func TestActionsMenu_UnavailableRowsAreDimmedWithTheirReason(t *testing.T) {
	m := openMenu(t, menuModel(t, &config.Config{}))

	screen := plainScreen(m)

	assert.Contains(t, screen, menuLabelOpenJira)
	assert.Contains(t, screen, "jira.instance_url")
	assert.Contains(t, screen, "notifications.teams.webhook_url")
	rows := menuRows(m.baseStack())
	var off []string
	for _, r := range rows {
		if r.unavailable != "" {
			off = append(off, r.label)
		}
	}
	assert.Contains(t, off, menuLabelOpenJira)
	assert.Contains(t, off, "notify")
	assert.NotContains(t, off, labelOpenMR)
}

func TestActionsMenu_RunningAnUnavailableRowToastsItsReason(t *testing.T) {
	m := openMenu(t, menuModel(t, &config.Config{}))
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "O")
	m, _ = settle(t, m, cmd)

	assert.Nil(t, m.actionsMenu, "the menu closes before the reason is shown")
	assert.Contains(t, plainScreen(m), "jira.instance_url")
	assert.Empty(t, desk.opened, "an unavailable action does not run")
}

func TestActionsMenu_EnterOnAnUnavailableRowToastsItsReason(t *testing.T) {
	m := openMenu(t, menuModel(t, &config.Config{}))
	rows := menuRows(m.baseStack())
	idx := -1
	for i, r := range rows {
		if r.label == menuLabelOpenJira {
			idx = i
		}
	}
	require.GreaterOrEqual(t, idx, 0)
	for range idx {
		m, _ = press(t, m, keyPress("down"))
	}

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.Contains(t, plainScreen(m), "jira.instance_url")
}

func TestActionsMenu_ListsAndRunsCustomCommands(t *testing.T) {
	cmds := []config.Command{{Name: menuCmdName, Key: "R", Binary: "echo"}}
	m := makeModelWithCommands(t, cmds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m = next.(Model)
	m = openMenu(t, m)

	screen := plainScreen(m)
	assert.Contains(t, screen, "commands")
	assert.Contains(t, screen, menuCmdName)

	m, cmd := pressAndRun(t, m, "R")

	assert.Nil(t, m.actionsMenu)
	assert.NotNil(t, cmd, "the configured command's own launcher runs")
}

func TestActionsMenu_SpaceDoesNothingWithoutASelectedMR(t *testing.T) {
	src := mocks.NewMockMergeRequestSource(t)
	m := New(context.Background(), &config.Config{}, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})
	next, _ := m.Update(FetchResultMsg{})
	m = next.(Model)
	require.Nil(t, m.focusedMR())

	m, cmd := press(t, m, keyPress("space"))

	assert.Nil(t, m.actionsMenu)
	assert.Nil(t, cmd)
}

func TestActionsMenu_OpensInDetails(t *testing.T) {
	m := menuModel(t, withTicketURL())
	m, _ = press(t, m, keyPress("enter"))
	require.True(t, m.showDetail)

	m = openMenu(t, m)

	screen := plainScreen(m)
	assert.Contains(t, screen, "Actions")
	assert.Contains(t, screen, labelOpenMR)
	assert.Contains(t, screen, labelDiff)
	assert.Contains(t, screen, "filter by author")
}

func TestActionsMenu_RunsADetailsActionOnTheDetailsMR(t *testing.T) {
	m := menuModel(t, withTicketURL())
	m, _ = press(t, m, keyPress("enter"))
	m = openMenu(t, m)
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "o")
	m, _ = settle(t, m, cmd)

	assert.Nil(t, m.actionsMenu)
	assert.True(t, m.showDetail, "the details panel stays open under the menu")
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

func TestActionsMenu_OpensInReviewLoad(t *testing.T) {
	h := newLoadHarness(t, domain.DefaultAppState())
	h.press("L")
	require.True(t, h.m.loadOpen)
	require.NotNil(t, h.m.focusedMR(), "the load view selects an MR line")

	h.press("space")

	require.NotNil(t, h.m.actionsMenu)
	screen := h.screen()
	assert.Contains(t, screen, "Actions")
	assert.Contains(t, screen, labelOpenMR)
	assert.Contains(t, screen, "filter by author")
	assert.NotContains(t, screen, "reviewers", "the load view has no reviewer editor to run")
}

func TestActionsMenu_QuitStillAsksFirstAndCancelReturnsToTheMenu(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))

	m, cmd := press(t, m, keyPress("q"))

	assert.False(t, producesQuit(cmd), "q only asks")
	require.NotNil(t, m.quitConfirm)
	assert.NotNil(t, m.actionsMenu, "the menu stays under the dialog")

	m, _ = press(t, m, keyPress(keyEsc))

	assert.Nil(t, m.quitConfirm)
	assert.NotNil(t, m.actionsMenu, "cancelling returns to the menu")
}

func TestActionsMenu_FooterShowsTheMenusOwnKeys(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))

	footer := ansi.Strip(m.footer.render(m.contextStack()))

	assert.Contains(t, footer, "run")
	assert.Contains(t, footer, "close")
}

// --- registry invariants ---

func TestActionsMenu_RowKeysNeverCollideWithTheMenusOwnKeys(t *testing.T) {
	for _, ctx := range AllContexts() {
		for _, a := range ctx.actions {
			if a.Menu == MenuNone {
				continue
			}
			for _, k := range a.Keys() {
				assert.False(t, ActionsMenuCtx.binds(k),
					"%s: %q is a menu action key but the menu itself answers to it", ctx.name, k)
			}
		}
	}
}

func TestActionsMenu_EveryContextOffersSpaceOnlyWhereItActsOnAnMR(t *testing.T) {
	for _, ctx := range []*Context{BoardCtx, DetailCtx, LoadCtx} {
		assert.True(t, ctx.binds("space"), "%s opens the actions menu with space", ctx.name)
	}
}

func TestKeyPressFor_RoundTripsEveryRegisteredKey(t *testing.T) {
	for _, ctx := range AllContexts() {
		for _, a := range ctx.actions {
			for _, k := range a.Keys() {
				assert.Equal(t, k, keyPressFor(k).String(), "%s: raw key %q", ctx.name, k)
			}
		}
	}
}
