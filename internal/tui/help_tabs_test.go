package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// uncapHelp lifts the help's body-row cap, so a test reading the screen sees a
// tab's every line instead of the window the card shows.
func uncapHelp(m Model) Model {
	m.helpModal.maxBody = unboundedRows
	return m
}

// helpOpen builds a board Model over the menu fixture and opens the help, its
// body uncapped.
func helpOpen(t *testing.T) Model {
	t.Helper()
	m := uncapHelp(menuModel(t, withTicketURL()))
	m = tap(t, m, "?")
	require.True(t, m.showHelp, "? must open the help")
	return m
}

// tap presses a key by its raw name, named keys included, and delivers the
// messages the press produced, as the runtime would.
func tap(t *testing.T, m Model, raw string) Model {
	t.Helper()
	return tapMsg(t, m, keyPressFor(raw))
}

func tapMsg(t *testing.T, m Model, msg tea.KeyPressMsg) Model {
	t.Helper()
	m, cmd := press(t, m, msg)
	m, _ = settle(t, m, cmd)
	return m
}

// resize gives the model a terminal of the given size.
func resize(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return next.(Model)
}

// typeText types s into the focused text input, one key press per character.
func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = tap(t, m, string(r))
	}
	return m
}

func backspace(t *testing.T, m Model) Model {
	t.Helper()
	return tapMsg(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
}

// --- tabs ---

func TestHelp_OpensOnTheKeysTabWithBothTabsNamed(t *testing.T) {
	m := helpOpen(t)

	screen := plainScreen(m)

	assert.Contains(t, screen, "Keys")
	assert.Contains(t, screen, "Legend")
	assert.Contains(t, screen, labelOpenMR, "the Keys tab lists the board's actions")
}

func TestHelp_TabSwitchesToTheLegendAndShiftTabBack(t *testing.T) {
	m := helpOpen(t)

	m = tap(t, m, "tab")
	legend := plainScreen(m)
	m = tap(t, m, "shift+tab")
	keys := plainScreen(m)

	assert.NotContains(t, legend, labelOpenMR, "the Legend tab replaces the key list")
	assert.Contains(t, keys, labelOpenMR)
}

func TestHelp_TabsWrapAround(t *testing.T) {
	m := helpOpen(t)

	for range int(helpTabCount) {
		m = tap(t, m, "tab")
	}

	assert.Equal(t, helpTabKeys, m.helpModal.tab, "tab from the last tab returns to the first")
	assert.Contains(t, plainScreen(m), labelOpenMR)

	m = tap(t, m, "shift+tab")

	assert.Equal(t, helpTabNews, m.helpModal.tab, "shift+tab from the first tab goes to the last")
	assert.NotContains(t, plainScreen(m), labelOpenMR)
}

func TestHelp_QuestionMarkAndEscCloseFromEveryTab(t *testing.T) {
	for _, closer := range []string{"?", "esc"} {
		for tab := range helpTabCount {
			t.Run(closer+"/"+tab.String(), func(t *testing.T) {
				m := helpOpen(t)
				for range int(tab) {
					m = tap(t, m, "tab")
				}

				m = tap(t, m, closer)

				assert.False(t, m.showHelp)
			})
		}
	}
}

func TestHelp_ReopensOnTheKeysTab(t *testing.T) {
	m := helpOpen(t)
	m = tap(t, m, "tab")
	m = tap(t, m, "esc")

	m = tap(t, m, "?")

	assert.Contains(t, plainScreen(m), labelOpenMR)
}

func TestHelp_ShowsItsOwnKeysInTheFooterAndHint(t *testing.T) {
	m := helpOpen(t)

	assert.Equal(t, HelpCtx, m.contextStack()[len(m.contextStack())-1])
	assert.Contains(t, plainScreen(m), renderHints(HelpCtx))

	m = tap(t, m, "tab")

	assert.Equal(t, HelpLegendCtx, m.contextStack()[len(m.contextStack())-1])
	assert.Contains(t, plainScreen(m), renderHints(HelpLegendCtx))
}

// helpShape is the card's line widths as it is drawn now.
func helpShape(m Model) []int { return layoutShape(m.helpModal.render(m.baseStack())) }

// The tab bar is where the reader's eye rests while they switch tabs, so
// nothing they do inside the help may resize the card (docs/tui-conventions.md,
// "Never move what the user is looking at").
func TestHelp_TheCardKeepsItsSizeOnEveryTabAndUnderEveryInput(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV035), newsReleases())
	m = resize(t, m, 140, 50)
	m = tap(t, m, "?")
	require.Equal(t, helpTabNews, m.helpModal.tab, "the help opens on What's new while it has unread entries")
	want := helpShape(m)

	m = tap(t, m, "down")
	assert.Equal(t, want, helpShape(m), "scrolling What's new")

	m = tap(t, m, "tab")
	require.Equal(t, helpTabKeys, m.helpModal.tab)
	assert.Equal(t, want, helpShape(m), "the Keys tab")

	m = tap(t, m, "/")
	assert.Equal(t, want, helpShape(m), "opening the filter")

	m = typeText(t, m, "zzzz")
	assert.Equal(t, want, helpShape(m), "a filter that matches nothing")

	m = tap(t, m, "esc")
	m = tap(t, m, "tab")
	require.Equal(t, helpTabLegend, m.helpModal.tab)
	assert.Equal(t, want, helpShape(m), "the Legend tab")
}

func TestHelp_TheCardNeverTakesMoreThanTheBodyCap(t *testing.T) {
	m := resize(t, menuModel(t, withTicketURL()), 140, 80)
	m = tap(t, m, "?")

	rows := len(helpShape(m))

	assert.LessOrEqual(t, rows, helpChromeRows+helpMaxBodyRows, "a tall terminal does not make a tall card")
}
