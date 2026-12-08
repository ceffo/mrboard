package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ceffo/toast"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

const (
	// newsMark flags what is new: the version widget, an unseen release and the
	// keys an unseen entry introduces.
	newsMark = "✦"
	// newsTextWidth is the widest an entry's text runs before it wraps.
	newsTextWidth = 72
	// newsTagWidth is the width of the widest kind tag, REMOVED.
	newsTagWidth = 7
	// newsIndent is how far an entry sits in from its release header.
	newsIndent = "  "
	// newsTagGap separates an entry's tag from its text.
	newsTagGap = "  "
	// newsKeyQuote delimits a key name in an entry's text.
	newsKeyQuote = "`"
)

// newsFeed is the changelog as the running build shows it, and what in it the
// user has not read yet (docs/adr/0018-changelog-entries.md). It holds plain
// data only, so a Model holding one stays comparable.
type newsFeed struct {
	// releases are the releases the What's new tab lists, newest first.
	releases []changelog.Release
	// unseen is the set of release versions the user has not read.
	unseen map[string]bool
	// newKeys is the set of key labels the releases unread at launch introduce. It
	// outlives reading them, so the Keys tab keeps flagging them for the session:
	// leaving What's new is exactly when the reader goes looking for those keys.
	newKeys map[string]bool
	// running is the build's release tag, empty for a build that is not a release.
	running string
	// firstRun is set on the first launch after install, which gets a tip in
	// place of a history it has no use for.
	firstRun bool
}

// hasUnseen reports whether any listed release is unread.
func (f newsFeed) hasUnseen() bool { return len(f.unseen) > 0 }

// markSeen is the feed once every release in it has been read. The keys those
// releases introduced stay flagged until the next launch.
func (f newsFeed) markSeen() newsFeed {
	f.unseen = nil
	return f
}

// withNewKeys is the feed with newKeys gathered from its unread releases.
func (f newsFeed) withNewKeys() newsFeed {
	f.newKeys = map[string]bool{}
	for _, r := range f.releases {
		if !f.unseen[r.Version] {
			continue
		}
		for _, e := range r.Entries {
			for _, k := range e.Keys {
				f.newKeys[k] = true
			}
		}
	}
	return f
}

// newsPlan is what a launch decides about the seen state.
type newsPlan struct {
	feed newsFeed
	// record is set when the seen version should be written now, without the user
	// doing anything: a fresh install, or an upgrade with nothing to read.
	record bool
	// seen is the version to record.
	seen string
}

// planNews decides what the build at version shows and records, given the
// bundled releases and the persisted last-seen version.
//
// A build that is not a plain release (a dev build, or one between tags) lists
// every release and Unreleased on top, but has no seen state: it never marks
// anything unseen and never writes, because it has no release to name. A
// release build lists its own history, newest first, without Unreleased.
func planNews(releases []changelog.Release, version, lastSeen string, fresh bool) newsPlan {
	if len(releases) == 0 {
		return newsPlan{}
	}
	running, isRelease := changelog.NormalizeVersion(version)
	if !isRelease {
		return newsPlan{feed: newsFeed{releases: releases}}
	}
	feed := newsFeed{running: running}
	for _, r := range releases {
		if !r.Unreleased() && changelog.CompareVersions(r.Version, running) <= 0 {
			feed.releases = append(feed.releases, r)
		}
	}
	if fresh {
		feed.firstRun = true
		return newsPlan{feed: feed, record: true, seen: running}
	}
	if changelog.CompareVersions(lastSeen, running) >= 0 {
		return newsPlan{feed: feed} // already read, or a downgrade, which never lowers it
	}
	// A state file written before the field existed counts every earlier release
	// as read; only the running one is news.
	unseen := map[string]bool{}
	for _, r := range feed.releases {
		if (lastSeen == "" && r.Version == running) ||
			(lastSeen != "" && changelog.CompareVersions(r.Version, lastSeen) > 0) {
			unseen[r.Version] = true
		}
	}
	if len(unseen) == 0 {
		return newsPlan{feed: feed, record: true, seen: running}
	}
	feed.unseen = unseen
	return newsPlan{feed: feed.withNewKeys()}
}

// firstRunTip names the keys that make the app discoverable. The actions key is
// left out when there is none.
func firstRunTip(helpKey, actionsKey string) string {
	tip := "press " + helpKey + " for help"
	if actionsKey != "" {
		tip += " · " + actionsKey + " for actions"
	}
	return tip
}

// newsToastText announces an upgrade.
func newsToastText(version, helpKey string) string {
	return fmt.Sprintf("updated to %s · press %s to see what's new", version, helpKey)
}

// newsNoticeCmd is the one toast a launch raises about news: the upgrade
// announcement while there are unread entries, the first-run tip on a fresh
// install, otherwise nothing.
func (m Model) newsNoticeCmd() tea.Cmd {
	helpKey := DefaultBaseKeyMap.Help.Help().Key
	switch {
	case m.news.hasUnseen():
		return toastCmd(toast.InfoAlert, newsToastText(m.news.running, helpKey))
	case m.news.firstRun:
		actionsKey := ""
		if m.keys.Actions.Enabled() {
			actionsKey = m.keys.Actions.Help().Key
		}
		return toastCmd(toast.InfoAlert, firstRunTip(helpKey, actionsKey))
	}
	return nil
}

// newsTag is the coloured tag of a kind: NEW, CHANGED, FIX, FASTER or REMOVED.
func (s Styles) newsTag(k changelog.Kind) string {
	switch k {
	case changelog.Added:
		return s.NewsTagAdded.Render("NEW")
	case changelog.Changed:
		return s.NewsTagChanged.Render("CHANGED")
	case changelog.Fixed:
		return s.NewsTagFixed.Render("FIX")
	case changelog.Faster:
		return s.NewsTagFaster.Render("FASTER")
	case changelog.Removed:
		return s.NewsTagRemoved.Render("REMOVED")
	}
	return s.HelpLabel.Render(strings.ToUpper(string(k)))
}

func releaseTitle(r changelog.Release) string {
	if r.Unreleased() {
		return "Unreleased"
	}
	return r.Version
}

// newsLines draws the What's new tab, one string per line, unwindowed. Every
// release shows its entries: the tab is a fixed-size card that scrolls, so a
// release folded to a summary line would only hide what the reader opened it for.
func (h helpModalWidget) newsLines() []string {
	feed := h.news
	if len(feed.releases) == 0 {
		return []string{h.styles.HelpUnavailable.Render("no changelog in this build")}
	}
	wrap := newsTextWidth
	if limit := h.maxRowWidth(); limit > 0 {
		wrap = min(wrap, max(limit-lip.Width(newsIndent)-newsTagWidth-lip.Width(newsTagGap), 1))
	}

	var lines []string
	for i, r := range feed.releases {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, h.styles.newsReleaseHeader(r, feed.unseen[r.Version]))
		for _, e := range r.Entries {
			lines = append(lines, h.styles.newsEntryLines(e, wrap)...)
		}
	}
	return lines
}

// newsReleaseHeader is the line over an expanded release, an unread one marked.
func (s Styles) newsReleaseHeader(r changelog.Release, unread bool) string {
	prefix := newsIndent
	if unread {
		prefix = s.NewsMarker.Render(newsMark) + " "
	}
	head := s.HelpSection.Render(releaseTitle(r))
	if !r.Date.IsZero() {
		head += s.HelpUnavailable.Render(" · " + r.Date.Format("2006-01-02"))
	}
	return prefix + head
}

// newsEntryLines draws one entry: its tag, then its text wrapped to width columns,
// the continuation lines under the first.
func (s Styles) newsEntryLines(e changelog.Entry, width int) []string {
	tag := s.newsTag(e.Kind)
	lead := newsIndent + tag + strings.Repeat(" ", newsTagWidth-lip.Width(tag)) + newsTagGap
	pad := strings.Repeat(" ", lip.Width(lead))
	wrapped := strings.Split(ansi.Wrap(e.Text, width, ""), "\n")
	inKey := false
	lines := make([]string, len(wrapped))
	for i, w := range wrapped {
		var styled string
		styled, inKey = s.styleNewsText(w, inKey)
		if i == 0 {
			lines[i] = lead + styled
		} else {
			lines[i] = pad + styled
		}
	}
	return lines
}

// styleNewsText styles one wrapped line of an entry's text: what sits between
// backticks is a key name and gets the help-key style, the rest the label
// style. inKey says whether the line starts inside a key name; the result says
// whether the next one does.
func (s Styles) styleNewsText(line string, inKey bool) (string, bool) {
	var b strings.Builder
	for i, seg := range strings.Split(line, newsKeyQuote) {
		if i > 0 {
			inKey = !inKey
		}
		switch {
		case seg == "":
		case inKey:
			b.WriteString(s.HelpKey.Render(seg))
		default:
			b.WriteString(s.HelpLabel.Render(seg))
		}
	}
	return b.String(), inKey
}

// newsBody draws the What's new tab, scrolled to the reader's position.
func (h helpModalWidget) newsBody(rows int) []string {
	lines := h.newsLines()
	start := min(h.scroll, max(len(lines)-rows, 0))
	return windowLines(lines, start, rows, h.styles)
}

// introducedBy reports whether one of the new keys is the key a help row shows.
func introducedBy(e helpEntry, newKeys map[string]bool) bool {
	return len(newKeys) > 0 && (newKeys[e.key] || newKeys[e.rawKey] ||
		slices.ContainsFunc(strings.Split(e.key, "/"), func(k string) bool { return newKeys[k] }))
}

// upcomingLines draws what updating would bring: each release's header and
// entries, wrapped to fit width columns, cut at maxLines (zero or less for no
// limit) with a last line counting the entries left out. It is the What's new
// tab's drawing, for releases the reader does not have yet. The cut never
// lands inside an entry or leaves a release header without an entry under it.
func (s Styles) upcomingLines(releases []changelog.Release, width, maxLines int) []string {
	wrap := max(width-lip.Width(newsIndent)-newsTagWidth-lip.Width(newsTagGap), 1)
	var lines []string
	var entryOf []int // the entry a line belongs to, -1 for a header or a blank line
	total := 0
	for i, r := range releases {
		if i > 0 {
			lines, entryOf = append(lines, ""), append(entryOf, -1)
		}
		lines, entryOf = append(lines, s.newsReleaseHeader(r, false)), append(entryOf, -1)
		for _, e := range r.Entries {
			for _, l := range s.newsEntryLines(e, wrap) {
				lines, entryOf = append(lines, l), append(entryOf, total)
			}
			total++
		}
	}
	if maxLines <= 0 || len(lines) <= maxLines {
		return lines
	}

	cut := maxLines - 1 // the last line is the count
	for cut > 0 && entryOf[cut] >= 0 && entryOf[cut] == entryOf[cut-1] {
		cut--
	}
	for cut > 0 && entryOf[cut-1] < 0 {
		cut--
	}
	shown := 0
	if cut > 0 {
		shown = entryOf[cut-1] + 1
	}
	more := fmt.Sprintf("… and %d more %s", total-shown, changeWord(total-shown))
	return append(lines[:cut], s.ScrollIndicator.Render(newsIndent+more))
}

// changeWord is "change" for one change and "changes" for any other count.
func changeWord(n int) string {
	if n == 1 {
		return "change"
	}
	return "changes"
}
