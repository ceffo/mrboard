package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/changelog"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

const (
	newsV035 = "v0.35.0"
	newsV036 = "v0.36.0"
	newsV037 = "v0.37.0"
	newsV038 = "v0.38.0"
	// newsBadge is the news marker, on the version widget, release headers and key rows.
	newsBadge = "✦"
	// Entry texts of the fixture the assertions read back off the screen.
	newsFlickerText = "Cards no longer flicker."
	newsRefreshText = "Refresh is quicker."
)

// newsReleases is a bundled changelog: an Unreleased bucket and four releases,
// newest first, the way the generator prints them.
func newsReleases() []changelog.Release {
	return []changelog.Release{
		{Entries: []changelog.Entry{{Kind: changelog.Added, Text: "Not shipped yet."}}},
		{
			Version: newsV038, Date: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC),
			Entries: []changelog.Entry{
				{Kind: changelog.Added, Text: "Press `space` for the actions menu.", Keys: []string{keySpace}},
				{Kind: changelog.Fixed, Text: newsFlickerText},
			},
		},
		{
			Version: newsV037,
			Entries: []changelog.Entry{
				{Kind: changelog.Added, Text: "Filter by author with `A`.", Keys: []string{"A"}},
				{Kind: changelog.Changed, Text: "Sorting remembers its direction."},
			},
		},
		{
			Version: newsV036,
			Entries: []changelog.Entry{
				{Kind: changelog.Faster, Text: newsRefreshText},
				{Kind: changelog.Removed, Text: "The old board."},
			},
		},
		{
			Version: newsV035,
			Entries: []changelog.Entry{
				{Kind: changelog.Added, Text: "Something new."},
				{Kind: changelog.Fixed, Text: "A first fix."},
				{Kind: changelog.Fixed, Text: "A second fix."},
			},
		},
	}
}

// newsModel boots a board Model running the given build version over a
// bundled changelog and a state store holding st.
func newsModel(t *testing.T, version string, st domain.AppState, rel []changelog.Release) (Model, *recordingStore) {
	t.Helper()
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchAll(mock.Anything, mock.Anything).Return(someMRs(), nil).Maybe()
	store := &recordingStore{state: st}
	m := New(context.Background(), &config.Config{}, src, store, noopSnapshotStore{},
		nil, nil, nil, nil, version, Options{Changelog: rel})
	m = resize(t, m, 200, 50)
	next, _ := m.Update(FetchResultMsg{MRs: someMRs()})
	return next.(Model), store
}

// upgraded is the state of a user who last read the changelog at version seen.
func upgraded(seen string) domain.AppState {
	st := domain.DefaultAppState()
	st.LastSeenVersion = seen
	return st
}

func freshInstall() domain.AppState {
	st := domain.DefaultAppState()
	st.Fresh = true
	return st
}

// noticeToasts runs what the model raises on startup and returns the toast texts.
func noticeToasts(t *testing.T, m Model) []string {
	t.Helper()
	var texts []string
	for _, msg := range flatten(m.newsNoticeCmd()) {
		tm, ok := msg.(toastMsg)
		require.True(t, ok, "the startup notice is a toast, got %T", msg)
		texts = append(texts, tm.text)
	}
	return texts
}

func helpScreen(m Model) string { return plainScreen(m) }

// --- the notice: badge, toast, landing ---

func TestWhatsNew_AfterAnUpgradeTheBadgeShowsAndAToastAnnouncesIt(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	assert.Contains(t, plainScreen(m), newsBadge, "the version widget carries the news badge")
	toasts := noticeToasts(t, m)
	require.Len(t, toasts, 1, "a single toast")
	assert.Contains(t, toasts[0], newsV038)
	assert.Contains(t, toasts[0], "?", "the toast names the key that opens it")
}

func TestWhatsNew_TheToastIsPartOfStartup(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	msg := findMsg[toastMsg](m.Init())

	require.NotNil(t, msg, "Init must raise the news toast")
	assert.Contains(t, msg.text, newsV038)
}

func TestWhatsNew_NothingOpensByItself(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	assert.False(t, m.showHelp)
}

func TestWhatsNew_QuestionMarkLandsOnWhatsNewWhileEntriesAreUnseen(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	m = tap(t, m, "?")

	require.True(t, m.showHelp)
	assert.Equal(t, helpTabNews, m.helpModal.tab)
	assert.Equal(t, HelpNewsCtx, m.helpModal.context())
	assert.Contains(t, helpScreen(m), newsFlickerText)
}

func TestWhatsNew_NoBadgeToastOrLandingOnceTheVersionIsSeen(t *testing.T) {
	m, store := newsModel(t, newsV038, upgraded(newsV038), newsReleases())

	assert.NotContains(t, plainScreen(m), newsBadge)
	assert.Empty(t, noticeToasts(t, m))
	m = tap(t, m, "?")
	assert.Equal(t, helpTabKeys, m.helpModal.tab)
	assert.Zero(t, store.saves, "nothing to record")
}

func TestWhatsNew_LeavingTheTabMarksEverythingSeenAndClearsTheBadge(t *testing.T) {
	m, store := newsModel(t, newsV038, upgraded(newsV037), newsReleases())
	m = tap(t, m, "?")
	require.Equal(t, helpTabNews, m.helpModal.tab)
	assert.NotEqual(t, newsV038, store.state.LastSeenVersion, "opening the tab alone does not mark it seen")

	m = tap(t, m, "tab")

	assert.Equal(t, newsV038, store.state.LastSeenVersion)
	assert.NotContains(t, plainScreen(m), newsBadge+" "+newsV038, "no entry is marked any more")
	m = tap(t, m, "esc")
	assert.NotContains(t, plainScreen(m), newsBadge, "the badge is gone from the footer")
	assert.Empty(t, noticeToasts(t, m))
	m = tap(t, m, "?")
	assert.Equal(t, helpTabKeys, m.helpModal.tab, "the next ? opens on the keys again")
}

func TestWhatsNew_ClosingTheHelpOnTheTabMarksItSeen(t *testing.T) {
	m, store := newsModel(t, newsV038, upgraded(newsV037), newsReleases())
	m = tap(t, m, "?")

	m = tap(t, m, "esc")

	assert.False(t, m.showHelp)
	assert.Equal(t, newsV038, store.state.LastSeenVersion)
	assert.NotContains(t, plainScreen(m), newsBadge)
}

func TestWhatsNew_SavingOtherSettingsKeepsTheLastSeenVersion(t *testing.T) {
	m, store := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	_, _ = m.Update(loadSettingsChangedMsg{})

	assert.Equal(t, newsV037, store.state.LastSeenVersion, "unseen entries stay unseen until the tab is left")
}

// --- which releases are unseen ---

func TestWhatsNew_UpgradingAcrossSeveralVersionsMarksEveryOneUnseen(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV035), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	for _, v := range []string{newsV036, newsV037, newsV038} {
		assert.Contains(t, screen, newsBadge+" "+v, "%s is unseen and marked", v)
	}
	assert.Contains(t, screen, newsRefreshText, "unseen releases are expanded")
	assert.Contains(t, screen, "Filter by author with A.", "key names lose their backticks")
}

func TestWhatsNew_EveryReleaseShowsItsEntriesAndOnlyUnseenOnesAreMarked(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	for _, text := range []string{
		newsFlickerText, "Sorting remembers its direction.",
		newsRefreshText, "A first fix.", "A second fix.",
	} {
		assert.Contains(t, screen, text, "a seen release lists its entries too")
	}
	assert.NotContains(t, screen, newsBadge+" "+newsV036, "a seen release is not marked")
}

func TestWhatsNew_AStateFileWithoutTheFieldTreatsEarlierReleasesAsSeen(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(""), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	assert.Contains(t, screen, newsBadge+" "+newsV038)
	assert.NotContains(t, screen, newsBadge+" "+newsV037, "only the running release is news")
	assert.Contains(t, screen, "Sorting remembers its direction.", "an earlier release is listed, just not marked")
}

func TestWhatsNew_AReleaseWithoutEntriesAdvancesTheSeenVersionSilently(t *testing.T) {
	rel := newsReleases()[3:] // v0.36.0 and v0.35.0: the running v0.40.0 shipped no entries of its own
	m, store := newsModel(t, "v0.40.0", upgraded(newsV036), rel)

	assert.Equal(t, "v0.40.0", store.state.LastSeenVersion)
	assert.NotContains(t, plainScreen(m), newsBadge)
	assert.Empty(t, noticeToasts(t, m))
}

func TestWhatsNew_ADowngradeNeverLowersTheSeenVersion(t *testing.T) {
	m, store := newsModel(t, newsV036, upgraded(newsV038), newsReleases())

	assert.Equal(t, newsV038, store.state.LastSeenVersion)
	assert.NotContains(t, plainScreen(m), newsBadge)
}

func TestWhatsNew_AReleaseBuildLeavesOutUnreleasedEntries(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	assert.NotContains(t, screen, "Unreleased")
	assert.NotContains(t, screen, "Not shipped yet.")
}

// --- a fresh install ---

func TestWhatsNew_AFreshInstallRecordsTheVersionSilentlyAndShowsAFirstRunTip(t *testing.T) {
	m, store := newsModel(t, newsV038, freshInstall(), newsReleases())

	assert.Equal(t, newsV038, store.state.LastSeenVersion, "set without the user doing anything")
	assert.NotContains(t, plainScreen(m), newsBadge, "there is no history to catch up on")
	toasts := noticeToasts(t, m)
	require.Len(t, toasts, 1)
	assert.Contains(t, toasts[0], "?", "the tip names the help key")
	assert.Contains(t, toasts[0], "space", "the tip names the actions key")
	m = tap(t, m, "?")
	assert.Equal(t, helpTabKeys, m.helpModal.tab)
}

func TestFirstRunTip_NamesTheActionsKeyOnlyWhenThereIsOne(t *testing.T) {
	assert.Equal(t, "press ? for help · space for actions", firstRunTip("?", "space"))
	assert.Equal(t, "press ? for help", firstRunTip("?", ""))
}

// --- dev builds ---

func TestWhatsNew_ADevBuildShowsUnreleasedAndNeverNotifiesOrWrites(t *testing.T) {
	for _, version := range []string{"dev", "v0.38.0-3-gabc1234", "v0.38.0-3-gabc1234-dirty"} {
		for _, st := range []domain.AppState{freshInstall(), upgraded(newsV035), upgraded("")} {
			m, store := newsModel(t, version, st, newsReleases())

			assert.Zero(t, store.saves, "%s: a dev build never writes the state", version)
			assert.Equal(t, st.LastSeenVersion, store.state.LastSeenVersion, version)
			assert.NotContains(t, plainScreen(m), newsBadge, version)
			assert.Empty(t, noticeToasts(t, m), version)
			m = tap(t, m, "?")
			assert.Equal(t, helpTabKeys, m.helpModal.tab, "%s: ? opens on the keys", version)
			m = tap(t, tap(t, m, "tab"), "tab")
			require.Equal(t, helpTabNews, m.helpModal.tab)
			screen := helpScreen(m)
			assert.Contains(t, screen, "Unreleased", version)
			assert.Contains(t, screen, "Not shipped yet.", version)
			assert.NotContains(t, screen, newsBadge+" ", "%s: nothing is marked as unseen", version)
			m = tap(t, m, "esc")
			assert.Zero(t, store.saves, "%s: leaving the tab writes nothing either", version)
		}
	}
}

func TestWhatsNew_ABuildWithoutABundleChangesNothing(t *testing.T) {
	m, store := newsModel(t, newsV038, freshInstall(), nil)

	assert.Zero(t, store.saves)
	assert.NotContains(t, plainScreen(m), newsBadge)
	assert.Empty(t, noticeToasts(t, m))
	m = tap(t, m, "?")
	assert.Equal(t, helpTabKeys, m.helpModal.tab)
}

// --- the tab ---

func TestWhatsNew_TheTabBarListsTheTabAfterTheLegend(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	keys := strings.Index(screen, "Keys")
	legend := strings.Index(screen, "Legend")
	news := strings.Index(screen, "What's new")
	assert.Greater(t, legend, keys)
	assert.Greater(t, news, legend)
}

func TestWhatsNew_EntriesCarryTheirKindTag(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV035), newsReleases())

	screen := helpScreen(tap(t, m, "?"))

	for tag, text := range map[string]string{
		"NEW":     "Filter by author",
		"CHANGED": "Sorting remembers",
		"FIX":     newsFlickerText,
		"FASTER":  newsRefreshText,
		"REMOVED": "The old board.",
	} {
		assert.Regexp(t, tag+`\s+`+regexp.QuoteMeta(text), screen)
	}
}

func TestWhatsNew_KindTagsUseTheThemeColours(t *testing.T) {
	st := NewStyles(LoadThemeByName("default"), true)

	want := map[changelog.Kind]string{
		changelog.Added:   st.NewsTagAdded.Render("NEW"),
		changelog.Changed: st.NewsTagChanged.Render("CHANGED"),
		changelog.Fixed:   st.NewsTagFixed.Render("FIX"),
		changelog.Faster:  st.NewsTagFaster.Render("FASTER"),
		changelog.Removed: st.NewsTagRemoved.Render("REMOVED"),
	}

	seen := map[string]bool{}
	for kind, rendered := range want {
		assert.Equal(t, rendered, st.newsTag(kind), kind)
		assert.False(t, seen[rendered], "each kind has its own colour")
		seen[rendered] = true
	}
}

func TestWhatsNew_KeyNamesInTheTextUseTheHelpKeyStyle(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())
	m = tap(t, m, "?")

	raw := strings.Join(m.helpModal.newsLines(), "\n")

	assert.Contains(t, raw, m.styles.HelpKey.Render("space"))
	assert.NotContains(t, ansi.Strip(raw), "`space`", "the backticks are markup, not text")
}

func TestWhatsNew_ScrollsWithTheArrowKeys(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV035), newsReleases())
	m = resize(t, m, 100, 24)
	m = tap(t, m, "?")
	require.Greater(t, len(m.helpModal.newsLines()), m.helpModal.bodyRows(),
		"the tab must overflow a 24-row terminal")
	before := helpScreen(m)
	assert.Contains(t, before, "↓ more")

	m = tap(t, m, "down")
	m = tap(t, m, "down")

	after := helpScreen(m)
	assert.NotEqual(t, before, after)
	assert.Contains(t, after, "↑ more")
	m = tap(t, tap(t, m, "up"), "up")
	assert.Equal(t, before, helpScreen(m))
}

func TestWhatsNew_LongEntriesWrapInsteadOfWideningTheCard(t *testing.T) {
	long := strings.Repeat("word ", 60)
	rel := []changelog.Release{{Version: newsV038, Entries: []changelog.Entry{{Kind: changelog.Added, Text: long}}}}
	m, _ := newsModel(t, newsV038, upgraded(newsV037), rel)
	m = resize(t, m, 100, 40)

	m = tap(t, m, "?")

	for _, line := range strings.Split(helpScreen(m), "\n") {
		assert.LessOrEqual(t, ansi.StringWidth(line), 100)
	}
}

// --- key markers on the Keys tab ---

func TestWhatsNew_KeysOfUnseenEntriesAreMarkedOnTheKeysTab(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV037), newsReleases())
	m = tap(t, tap(t, uncapHelp(m), "?"), "tab")
	require.Equal(t, helpTabKeys, m.helpModal.tab)

	lines := strings.Split(helpScreen(m), "\n")

	assert.Contains(t, rowLine(t, lines, "actions"), newsBadge, "space is in an unseen entry's keys")
	assert.NotContains(t, rowLine(t, lines, "quit"), newsBadge)
}

func TestWhatsNew_AKeyFromASeenEntryIsNotMarked(t *testing.T) {
	m, _ := newsModel(t, newsV038, upgraded(newsV038), newsReleases())
	m = tap(t, uncapHelp(m), "?")
	require.Equal(t, helpTabKeys, m.helpModal.tab)

	assert.NotContains(t, rowLine(t, strings.Split(helpScreen(m), "\n"), "actions"), newsBadge)
}

func TestWhatsNew_MarkersStayForTheSessionAndGoAtTheNextLaunch(t *testing.T) {
	m, store := newsModel(t, newsV038, upgraded(newsV037), newsReleases())
	m = tap(t, tap(t, uncapHelp(m), "?"), "tab") // leaving What's new marks it seen
	m = tap(t, tap(t, m, "esc"), "?")
	assert.Contains(t, rowLine(t, strings.Split(helpScreen(m), "\n"), "actions"), newsBadge,
		"the reader who just left What's new is still looking for the new keys")

	next, _ := newsModel(t, newsV038, store.state, newsReleases())
	next = uncapHelp(next)
	next = tap(t, next, "?")

	assert.NotContains(t, rowLine(t, strings.Split(helpScreen(next), "\n"), "actions"), newsBadge)
}

// rowLine is the screen line of the help row labelled label.
func rowLine(t *testing.T, lines []string, label string) string {
	t.Helper()
	for _, l := range lines {
		if _, after, ok := strings.Cut(l, "  "+label); ok {
			cell, _, _ := strings.Cut(after, helpColumnGap)
			return label + cell
		}
	}
	require.Failf(t, "row not found", "no help row labelled %q", label)
	return ""
}

// --- upcoming releases (the update dialog) ---

func upcomingFixture() []changelog.Release {
	return []changelog.Release{
		{Version: "v0.3.0", Entries: []changelog.Entry{
			{Kind: changelog.Added, Text: "Three one."}, {Kind: changelog.Fixed, Text: "Three two."},
		}},
		{Version: "v0.2.0", Entries: []changelog.Entry{
			{Kind: changelog.Added, Text: "Two one."}, {Kind: changelog.Added, Text: "Two two."},
		}},
	}
}

func TestUpcomingLines_DrawsEveryReleaseAndEntryWhenThereIsRoom(t *testing.T) {
	st := NewStyles(LoadThemeByName("default"), true)

	lines := st.upcomingLines(upcomingFixture(), 60, 0)

	text := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"v0.3.0", "Three one.", "Three two.", "v0.2.0", "Two one.", "Two two."} {
		assert.Contains(t, text, want)
	}
	assert.NotContains(t, text, "more change")
}

func TestUpcomingLines_CutsBetweenEntriesAndCountsWhatItLeftOut(t *testing.T) {
	st := NewStyles(LoadThemeByName("default"), true)

	// header, two entries, blank, header, two entries: 8 lines; 5 fit with the count
	lines := st.upcomingLines(upcomingFixture(), 60, 5)

	require.Len(t, lines, 4, "the cut backs off to the last whole entry, then the count follows")
	text := ansi.Strip(strings.Join(lines, "\n"))
	assert.Contains(t, text, "Three two.")
	assert.NotContains(t, text, "v0.2.0", "a release header is never left without its entries")
	assert.Contains(t, text, "… and 2 more changes")
}

func TestChangeWord(t *testing.T) {
	assert.Equal(t, "change", changeWord(1))
	assert.Equal(t, "changes", changeWord(0))
	assert.Equal(t, "changes", changeWord(2))
}
