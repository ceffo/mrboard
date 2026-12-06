package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
)

// boardFooterOrder is the board footer, widest to narrowest: what it shows
// first is what survives longest. Entry keys and `space actions` only; keys
// that act on the selected MR live in the actions menu.
var boardFooterOrder = []string{
	"details", "actions", "toggle view", labelReviewLoad, "settings", "refresh",
}

func footerLabels(items []footerItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.label
	}
	return out
}

func TestBoardFooter_ShowsEntryKeysAndTheActionsMenu(t *testing.T) {
	enableBoardEntryKeys()
	assert.Equal(t, boardFooterOrder, footerLabels(BoardCtx.footerItems()))
}

func TestBoardFooter_NavigationArrowsLiveInHelpOnly(t *testing.T) {
	enableBoardEntryKeys()
	sections := helpSections([]*Context{BaseCtx, BoardCtx})
	var help []string
	for _, s := range sections {
		for _, e := range s.entries {
			help = append(help, e.label)
		}
	}

	assert.Subset(t, help, []string{"up", labelDown, "left", "right"})
	assert.NotContains(t, footerLabels(BoardCtx.footerItems()), "move")
}

func TestBoardFooter_WideTerminalShowsEveryItemInOrder(t *testing.T) {
	enableBoardEntryKeys()
	f := newFooterWidget(NewStyles(LoadThemeByName("default"), true), newTestVersionWidget("v0.0.0"))
	f.SetWidth(200)

	line := ansi.Strip(f.render([]*Context{BaseCtx, BoardCtx}))

	at := -1
	for _, label := range append(append([]string{labelHelp}, boardFooterOrder...), "quit") {
		i := strings.Index(line, label)
		require.GreaterOrEqual(t, i, 0, "footer is missing %q: %q", label, line)
		assert.Greater(t, i, at, "%q is out of order in %q", label, line)
		at = i
	}
	assert.NotContains(t, line, "↑↓←→")
}

func TestBoardFooter_NarrowTerminalDropsLowestPriorityFirst(t *testing.T) {
	enableBoardEntryKeys()
	for width := 200; width >= 24; width -= 4 {
		f := newFooterWidget(NewStyles(LoadThemeByName("default"), true), newTestVersionWidget("v0.0.0"))
		f.SetWidth(width)
		line := ansi.Strip(f.render([]*Context{BaseCtx, BoardCtx}))

		kept := 0
		for _, label := range boardFooterOrder {
			if strings.Contains(line, label) {
				kept++
			}
		}
		for i, label := range boardFooterOrder {
			assert.Equal(t, i < kept, strings.Contains(line, label),
				"width %d: items drop from the end of the order, but %q disagrees: %q", width, label, line)
		}
		assert.Contains(t, line, "help", "width %d", width)
		assert.Contains(t, line, "quit", "width %d", width)
	}
}

func TestOpenTicketKey_IsShiftOAndJIsUnbound(t *testing.T) {
	m := menuModel(t, withTicketURL())
	desk := fakeDesktop(t)

	m, cmd := press(t, m, keyPress("J"))
	m, _ = settle(t, m, cmd)
	assert.Empty(t, desk.opened, "J no longer opens the ticket")
	assert.NotContains(t, plainScreen(m), "jira.instance_url", "an unbound key says nothing")

	m, cmd = press(t, m, keyPress("O"))
	_, _ = settle(t, m, cmd)
	require.Len(t, desk.opened, 1)
	assert.Contains(t, desk.opened[0], menuJiraURL)
}

func TestOpenTicketRow_ShowsItsNewKeyInTheMenu(t *testing.T) {
	m := openMenu(t, menuModel(t, withTicketURL()))

	var row menuRow
	for _, r := range menuRows(m.baseStack()) {
		if r.label == menuLabelOpenJira {
			row = r
		}
	}

	assert.Equal(t, "O", row.key)
	assert.Equal(t, "O", row.rawKey)
}

func TestHeaderScopes_ShowTheKeyThatClearsThem(t *testing.T) {
	h := testHeader(160, 6)
	h.SetFilterState(26, headerFilterState{Mine: true, Sprint: true, Ticket: ticketOD1, Author: authorOlivia})

	out := plain(h.render())

	for _, want := range []string{"me (tab)", "sprint (S)", "OD-1 (I)", "author @" + authorOlivia + " (A)"} {
		assert.Contains(t, out, want)
	}
}

func TestHeaderReductions_ShowNoClearingKey(t *testing.T) {
	h := testHeader(160, 6)
	h.SetFilterState(26, headerFilterState{Columns: 1, Assignees: 3, Reviewers: 2, Tickets: 5})

	out := plain(h.render())

	assert.NotContains(t, out, "(")
	for _, want := range []string{"col×1", "asg×3", "rev×2", "tkt×5"} {
		assert.Contains(t, out, want)
	}
}

func TestHeaderScopes_StillDropWholeWhenNarrow(t *testing.T) {
	h := testHeader(40, 1)
	h.SetFilterState(26, headerFilterState{Mine: true, Sprint: true, Ticket: ticketOD1, Author: authorOlivia})

	out := plain(h.render())

	assert.Contains(t, out, "1/26 mrs")
	for _, seg := range []struct{ whole, key string }{
		{"me (tab)", "(tab)"}, {"sprint (S)", "(S)"}, {"OD-1 (I)", "(I)"}, {"author @" + authorOlivia + " (A)", "(A)"},
	} {
		if !strings.Contains(out, seg.whole) {
			assert.NotContains(t, out, seg.key, "a dropped segment never leaves its key behind: %q", out)
		}
	}
	assert.Regexp(t, `\+\d`, out)
}

func TestFiltersFromTheBoardShowTheirClearingKeyInTheHeader(t *testing.T) {
	m := menuModel(t, &config.Config{Jira: config.Jira{InstanceURL: menuJiraURL}})

	m, _ = press(t, m, keyPress("A"))

	assert.True(t, slices.ContainsFunc(strings.Split(plainScreen(m), "\n"), func(l string) bool {
		return strings.Contains(l, "author @") && strings.Contains(l, "(A)")
	}), "pressing A shows the author scope with the key that undoes it")
}

// enableBoardEntryKeys turns on the board actions whose availability follows the
// configuration. The default keymap is shared, and every Model construction
// settles it, so a footer test sets the state it asserts on.
func enableBoardEntryKeys() {
	DefaultBoardKeyMap.ToggleView.Enable()
	DefaultBoardKeyMap.Load.Enable()
}

// Strings the grammar tests share. They are constants so the lint rule against
// repeated literals stays satisfied across the package's test files.
const (
	labelReviewLoad = "review load"
	labelHelp       = "help"
	labelNotify     = "notify"
	labelUndraft    = "undraft"
	labelDown       = "down"
	labelOpenMR     = "open MR"
	labelDiff       = "diff"
	ctxLoad         = "load"
	ctxSettings     = "settings"
	keyTab          = "tab"
	keySpace        = "space"
	ticketOD1       = "OD-1"
	authorOlivia    = "olivia"
)
