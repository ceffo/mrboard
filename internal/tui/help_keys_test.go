package tui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
)

// --- layout ---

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

	assert.Contains(t, screen, "review load ·")
	assert.Contains(t, screen, "notify ·")
	assert.Equal(t, "review load · "+reasonNoSprintBoard, helpRowText(t, m, "review load"))
	assert.Equal(t, "notify · "+reasonNoNotifier, helpRowText(t, m, "notify"))
}

// helpRowText is the Keys row labelled label as drawn in a column wide enough
// for it not to wrap, its key left out.
func helpRowText(t *testing.T, m Model, label string) string {
	t.Helper()
	for _, s := range m.helpModal.sections(m.baseStack()) {
		for _, e := range s.entries {
			if e.label == label {
				lines := m.helpModal.renderRow(e, 0, unwrappedRowWidth)
				require.Len(t, lines, 1)
				_, text, _ := strings.Cut(ansi.Strip(lines[0]), helpKeyGap)
				return strings.TrimSpace(text)
			}
		}
	}
	require.Failf(t, "row not found", "no Keys row labelled %q", label)
	return ""
}

// unwrappedRowWidth is a column wide enough for any Keys row.
const unwrappedRowWidth = 500

func TestHelpKeys_AReasonLongerThanTheColumnWrapsUnderItsRow(t *testing.T) {
	m := uncapHelp(menuModel(t, &config.Config{}))
	const width = 30
	for _, s := range m.helpModal.sections(m.baseStack()) {
		for _, e := range s.entries {
			if e.label != "notify" {
				continue
			}
			lines := m.helpModal.renderRow(e, 2, width)

			assert.Greater(t, len(lines), 1)
			for _, l := range lines {
				assert.LessOrEqual(t, ansi.StringWidth(l), width)
			}
			assert.True(t, strings.HasPrefix(ansi.Strip(lines[1]), "    "), "the reason carries on under the label")
		}
	}
}

func TestHelpKeys_SectionsSitSideBySideInColumns(t *testing.T) {
	m := helpOpen(t)

	side := false
	for _, line := range strings.Split(plainScreen(m), "\n") {
		titles := 0
		for _, title := range []string{"Navigate", "Act", "View", "General"} {
			if slices.Contains(strings.Fields(line), title) {
				titles++
			}
		}
		side = side || titles > 1
	}

	assert.True(t, side, "a wide card puts two sections on the same lines")
}

// helpPageIndicator matches the Keys tab's page indicator.
var helpPageIndicator = regexp.MustCompile(`page (\d+/\d+)`)

// helpPage is the page indicator the Keys tab shows, "" when it has one page.
func helpPage(m Model) string {
	if found := helpPageIndicator.FindStringSubmatch(plainScreen(m)); found != nil {
		return found[1]
	}
	return ""
}

func TestHelpKeys_ShortTerminalPagesTheColumns(t *testing.T) {
	m := resize(t, helpOpen(t), 100, 30)
	pages := len(m.helpModal.keysPages(m.baseStack()))
	require.Greater(t, pages, 1, "the fixture must overflow a 100×30 terminal")
	first := plainScreen(m)
	assert.Equal(t, "1/"+strconv.Itoa(pages), helpPage(m))

	m = tap(t, m, "down")

	assert.Equal(t, "2/"+strconv.Itoa(pages), helpPage(m))
	assert.NotEqual(t, first, plainScreen(m))

	for _, k := range []string{"k", "pgdown", "j", "pgup", "up"} {
		m = tap(t, m, k)
	}
	assert.Equal(t, first, plainScreen(m), "j/k and pgup/pgdn turn pages too")
}

func TestHelpKeys_PagingStopsAtBothEnds(t *testing.T) {
	m := resize(t, helpOpen(t), 100, 30)
	pages := len(m.helpModal.keysPages(m.baseStack()))

	m = tap(t, m, "up")
	assert.Equal(t, "1/"+strconv.Itoa(pages), helpPage(m), "up on the first page stays on it")

	for range pages + 2 {
		m = tap(t, m, "down")
	}

	assert.Equal(t, strconv.Itoa(pages)+"/"+strconv.Itoa(pages), helpPage(m), "down on the last page stays on it")
}

func TestHelpKeys_OnePageNeedsNoIndicator(t *testing.T) {
	assert.Empty(t, helpPage(helpOpen(t)))
}

func TestHelpKeys_EnterRunsNothing(t *testing.T) {
	m := helpOpen(t)
	desk := fakeDesktop(t)

	m, cmd := pressAndRun(t, m, "enter")
	m, _ = settle(t, m, cmd)

	assert.True(t, m.showHelp, "the key list is a reference: enter does not close it")
	assert.Empty(t, desk.opened)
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
	assert.Empty(t, m.helpModal.sections(m.baseStack()), "no board key is called esc, and the key text is matched")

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

func TestHelpKeys_ArrowsTurnPagesWhileFiltering(t *testing.T) {
	m := resize(t, tap(t, helpOpen(t), "/"), 100, 30)
	m = typeText(t, m, "e")
	pages := len(m.helpModal.keysPages(m.baseStack()))
	require.Greater(t, pages, 1, "the filtered list must overflow a 100×30 terminal")

	m = tap(t, m, "down")

	assert.Equal(t, "2/"+strconv.Itoa(pages), helpPage(m))
	assert.Contains(t, plainScreen(m), "/ e▏", "the arrows page, they do not type")
}

func TestHelpKeys_TypingReturnsToTheFirstPage(t *testing.T) {
	m := resize(t, helpOpen(t), 100, 30)
	m = tap(t, m, "down")
	m = tap(t, m, "/")

	m = typeText(t, m, "e")

	assert.Equal(t, 0, m.helpModal.page)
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
