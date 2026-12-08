package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
)

// markedRow is the Keys row the cursor is on, as drawn: the line carrying the
// cursor marker, without it.
func markedRow(t *testing.T, m Model) string {
	t.Helper()
	var marked []string
	for _, line := range strings.Split(plainScreen(m), "\n") {
		if _, after, ok := strings.Cut(line, "▸ "); ok {
			marked = append(marked, strings.TrimSpace(strings.Split(after, "│")[0]))
		}
	}
	require.Len(t, marked, 1, "exactly one row carries the cursor")
	return marked[0]
}

// moveToRow presses down until the cursor is on the row labelled label.
func moveToRow(t *testing.T, m Model, label string) Model {
	t.Helper()
	for range 100 {
		if strings.Contains(markedRow(t, m), label) {
			return m
		}
		m = tap(t, m, "down")
	}
	require.Failf(t, "row not found", "no Keys row labelled %q", label)
	return m
}

// --- cursor ---

func TestHelpKeys_CursorStartsOnTheFirstRowAndFollowsTheArrows(t *testing.T) {
	m := helpOpen(t)
	first := markedRow(t, m)

	m = tap(t, m, "down")
	second := markedRow(t, m)
	m = tap(t, m, "up")

	assert.NotEqual(t, first, second)
	assert.Equal(t, first, markedRow(t, m))
}

func TestHelpKeys_CursorStopsAtBothEnds(t *testing.T) {
	m := helpOpen(t)
	first := markedRow(t, m)

	m = tap(t, m, "up")
	assert.Equal(t, first, markedRow(t, m), "up on the first row stays on it")

	rows := len(m.helpModal.rows(m.baseStack()))
	for range rows + 5 {
		m = tap(t, m, "down")
	}
	last := markedRow(t, m)
	m = tap(t, m, "down")

	assert.Equal(t, last, markedRow(t, m), "down on the last row stays on it")
}

func TestHelpKeys_JAndKMoveTheCursorToo(t *testing.T) {
	m := helpOpen(t)
	first := markedRow(t, m)

	m = tap(t, m, "j")
	moved := markedRow(t, m)
	m = tap(t, m, "k")

	assert.NotEqual(t, first, moved)
	assert.Equal(t, first, markedRow(t, m))
}

func TestHelpKeys_ListsEveryReachableActionGroupedByCategory(t *testing.T) {
	m := helpOpen(t)
	screen := plainScreen(m)

	for _, want := range []string{"Navigate", "Act", "View", "General", labelOpenMR, labelDiff, "refresh"} {
		assert.Contains(t, screen, want)
	}
}

func TestHelpKeys_UnavailableActionsStayDimmedWithTheirReason(t *testing.T) {
	m := uncapHelp(menuModel(t, &config.Config{}))
	m = tap(t, m, "?")

	screen := plainScreen(m)

	assert.Contains(t, screen, "review load · "+reasonNoSprintBoard)
	assert.Contains(t, screen, "notify · "+reasonNoNotifier)
}

func TestHelpKeys_ShortTerminalWindowsTheListAroundTheCursor(t *testing.T) {
	m := helpOpen(t)
	m = resize(t, m, 120, 24)
	rows := len(m.helpModal.rows(m.baseStack()))
	require.Greater(t, rows, m.helpModal.bodyRows(), "the fixture must overflow a 24-row terminal")

	assert.Contains(t, plainScreen(m), "↓ more")

	for range rows {
		m = tap(t, m, "down")
	}

	assert.Contains(t, plainScreen(m), "↑ more")
	assert.NotContains(t, plainScreen(m), "↓ more")
	assert.NotEmpty(t, markedRow(t, m), "the cursor row is always on screen")
}

// --- running a row ---

func TestHelpKeys_EnterClosesHelpAndRunsTheHighlightedAction(t *testing.T) {
	m := moveToRow(t, helpOpen(t), labelOpenMR)
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.False(t, m.showHelp, "running an action closes the help")
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

func TestHelpKeys_EnterRunsTheActionsOwnImplementation(t *testing.T) {
	m := moveToRow(t, helpOpen(t), labelDiff)

	m, _ = pressAndRun(t, m, "enter")

	assert.False(t, m.showHelp)
	assert.Equal(t, overlayKindDiffView, m.overlay.active(), "the help runs the board's own diff action")
}

func TestHelpKeys_EnterOnAnUnavailableActionClosesHelpAndGivesItsReason(t *testing.T) {
	m := menuModel(t, &config.Config{})
	m = tap(t, m, "?")
	m = moveToRow(t, m, "review load")

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.False(t, m.showHelp)
	assert.False(t, m.loadOpen, "an unavailable action must not run")
	assert.Contains(t, plainScreen(m), settingBoardID, "the reason is toasted, as when the key is pressed")
}

func TestHelpKeys_EnterOnTheHelpRowKeepsHelpOpen(t *testing.T) {
	m := moveToRow(t, helpOpen(t), "help")

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.True(t, m.showHelp, "help is already open: its own row runs nothing")
}

func TestHelpKeys_EnterOnQuitAsksBeforeQuitting(t *testing.T) {
	m := moveToRow(t, helpOpen(t), "quit")

	m, cmd := pressAndRun(t, m, "enter")
	m, quit := settle(t, m, cmd)

	assert.False(t, quit, "quit goes through its confirmation like the q key")
	assert.False(t, m.showHelp)
	assert.NotNil(t, m.quitConfirm)
}

func TestHelpKeys_RunsOverTheActionsMenuToo(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))
	m = tap(t, m, "?")
	require.True(t, m.showHelp)
	m = moveToRow(t, m, labelOpenMR)
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.False(t, m.showHelp)
	assert.Nil(t, m.actionsMenu, "running an action leaves no panel behind")
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

// --- filter ---

func TestHelpKeys_SlashStartsAFilterThatCapturesText(t *testing.T) {
	m := helpOpen(t)

	m = tap(t, m, "/")

	assert.Equal(t, HelpFilterCtx, m.contextStack()[len(m.contextStack())-1])
	assert.True(t, m.helpModal.context().CapturesText())
	assert.Contains(t, plainScreen(m), "/ ▏")
}

func TestHelpKeys_FilterMatchesTheLabel(t *testing.T) {
	m := tap(t, helpOpen(t), "/")

	m = typeText(t, m, labelDiff)

	screen := plainScreen(m)
	assert.Contains(t, screen, "/ diff")
	assert.Contains(t, screen, labelDiff)
	assert.NotContains(t, screen, labelOpenMR)
	assert.NotContains(t, screen, "refresh")
}

func TestHelpKeys_FilterMatchesTheKey(t *testing.T) {
	m := tap(t, helpOpen(t), "/")

	m = typeText(t, m, "esc")
	assert.Empty(t, m.helpModal.rows(m.baseStack()), "no board key is called esc, and the key text is matched")

	m = backspace(t, m)
	m = backspace(t, m)
	m = backspace(t, m)
	m = typeText(t, m, ",")

	assert.Contains(t, plainScreen(m), "settings", "the settings row carries the key ,")
	assert.NotContains(t, plainScreen(m), labelOpenMR)
}

func TestHelpKeys_FilterIsCaseInsensitive(t *testing.T) {
	m := tap(t, helpOpen(t), "/")

	m = typeText(t, m, "OPEN mr")

	assert.Contains(t, plainScreen(m), labelOpenMR)
}

func TestHelpKeys_FilterTypesQuestionMarkAndQAndJAsText(t *testing.T) {
	m := tap(t, helpOpen(t), "/")

	m = typeText(t, m, "q?j")

	assert.True(t, m.showHelp, "? is text while filtering, not the close key")
	assert.Nil(t, m.quitConfirm, "q is text while filtering, not a quit request")
	assert.Contains(t, plainScreen(m), "/ q?j")
}

func TestHelpKeys_FilterWithNoMatchSaysSo(t *testing.T) {
	m := tap(t, helpOpen(t), "/")

	m = typeText(t, m, "zzzz")

	assert.Contains(t, plainScreen(m), "no key matches")
}

func TestHelpKeys_BackspaceEditsTheFilterAndEmptyBackspaceLeavesIt(t *testing.T) {
	m := tap(t, helpOpen(t), "/")
	m = typeText(t, m, "dif")
	m = backspace(t, m)
	assert.Contains(t, plainScreen(m), "/ di▏")

	m = backspace(t, m)
	m = backspace(t, m)
	assert.Equal(t, HelpFilterCtx, m.helpModal.context(), "an emptied filter still has focus")

	m = backspace(t, m)

	assert.Equal(t, HelpCtx, m.helpModal.context(), "backspace on an empty filter leaves it")
}

func TestHelpKeys_EscClearsTheFilterBeforeClosingHelp(t *testing.T) {
	m := tap(t, helpOpen(t), "/")
	m = typeText(t, m, labelDiff)

	m = tap(t, m, "esc")

	assert.True(t, m.showHelp, "the first esc only clears the filter")
	assert.Equal(t, HelpCtx, m.helpModal.context())
	assert.Contains(t, plainScreen(m), labelOpenMR, "the whole list is back")
	assert.NotContains(t, plainScreen(m), "/ diff")

	m = tap(t, m, "esc")

	assert.False(t, m.showHelp, "the second esc closes the help")
}

func TestHelpKeys_ArrowsAndEnterWorkWhileFiltering(t *testing.T) {
	m := tap(t, helpOpen(t), "/")
	m = typeText(t, m, "o")
	desk := fakeDesktop(t)
	m = moveToRow(t, m, labelOpenMR)

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.False(t, m.showHelp)
	assert.Equal(t, []string{menuMRURL}, desk.opened)
}

func TestHelpKeys_EnterRunsTheFilteredRowNotTheOneItHadBefore(t *testing.T) {
	m := tap(t, helpOpen(t), "/")
	m = typeText(t, m, "copy")
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "enter")
	_, _ = settle(t, m, cmd)

	assert.Equal(t, []string{menuMRURL}, desk.copied)
	assert.Empty(t, desk.opened)
}

func TestHelpKeys_FilterIsForgottenWhenHelpIsReopened(t *testing.T) {
	m := tap(t, helpOpen(t), "/")
	m = typeText(t, m, labelDiff)
	m = tap(t, m, "esc")
	m = tap(t, m, "esc")

	m = tap(t, m, "?")

	assert.Equal(t, HelpCtx, m.helpModal.context())
	assert.Contains(t, plainScreen(m), labelOpenMR)
}

func TestHelpKeys_SlashIsInertOnTheLegend(t *testing.T) {
	m := tap(t, helpOpen(t), "tab")

	m = tap(t, m, "/")

	assert.Equal(t, HelpLegendCtx, m.helpModal.context())
}

func TestHelpKeys_TitleNamesTheLayerNotTheConfiguredCommands(t *testing.T) {
	m := helpOpen(t)

	assert.Contains(t, plainScreen(m), "Help · Board")
}
