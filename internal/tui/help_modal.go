package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
)

// helpTab identifies one tab of the '?' help.
type helpTab int

// Help tabs, in the order the tab bar lists them.
const (
	helpTabKeys   helpTab = iota // every key reachable from the current screen
	helpTabLegend                // what the board's glyphs, colours and header segments mean
	helpTabNews                  // what changed in each release
	helpTabCount
)

func (t helpTab) String() string {
	switch t {
	case helpTabKeys:
		return "Keys"
	case helpTabLegend:
		return "Legend"
	case helpTabNews:
		return "What's new"
	default:
		return "Other"
	}
}

// closeHelpMsg asks the root model to close the help.
type closeHelpMsg struct{}

func closeHelpCmd() tea.Msg { return closeHelpMsg{} }

const (
	// helpChromeRows is the card's height outside its body: border, title, tab
	// bar, filter line, the blank lines and the hint.
	helpChromeRows = 12
	// helpMinBodyRows is the fewest body rows the card keeps on a short terminal.
	helpMinBodyRows = 6
	// helpMaxBodyRows is the most body rows the card takes, so the help stays a
	// card over the board and never fills the screen.
	helpMaxBodyRows = 18
	// helpCardMargin is the width the card's border, padding and the overlay's
	// own margin take from the terminal.
	helpCardMargin = 8
	// helpKeyGap separates a row's key from its label.
	helpKeyGap = "  "
	// unboundedRows is the body height on a terminal whose size is not known yet.
	unboundedRows = 1 << 30
)

// helpModalWidget is the '?' help: a tab bar over either the key list or the
// legend. It owns the tab, the cursor and the filter being typed; whether it is
// open, and what running a row means, belong to the root model, which hands it
// the context stack of the layer the help was opened over.
type helpModalWidget struct {
	styles       Styles
	iconResolver IssueTypeIconResolver // resolves the card's issue-type icons for the legend
	width        int                   // terminal width, used to cap the card size
	height       int
	maxBody      int      // the most body rows the card takes, whatever the terminal allows
	news         newsFeed // the changelog: the What's new tab, and the keys it marks on the Keys tab

	tab       helpTab
	cursor    int    // Keys: index among the rows the filter leaves
	scroll    int    // Legend and What's new: first visible line
	filter    string // Keys: the filter text
	filtering bool   // Keys: the filter input has focus
}

func newHelpModalWidget(styles Styles, iconResolver IssueTypeIconResolver) helpModalWidget {
	return helpModalWidget{styles: styles, iconResolver: iconResolver, maxBody: helpMaxBodyRows}
}

// SetStyles updates the modal's style set.
func (h *helpModalWidget) SetStyles(s Styles) { h.styles = s }

// SetNews hands the widget the changelog it shows.
func (h *helpModalWidget) SetNews(f newsFeed) { h.news = f }

// SetSize records the terminal size used to cap the card dimensions.
func (h *helpModalWidget) SetSize(w, ht int) { h.width, h.height = w, ht }

// opened returns the widget as it is when the help is opened: at the top, with
// no filter, on the Keys tab, or on What's new while it has unread entries.
func (h helpModalWidget) opened() helpModalWidget {
	h.tab, h.cursor, h.scroll, h.filter, h.filtering = helpTabKeys, 0, 0, "", false
	if h.news.hasUnseen() {
		h.tab = helpTabNews
	}
	return h
}

// context is the keybinding context of what the help is showing: the filter
// while it is typed, the Legend tab, or the Keys tab.
func (h helpModalWidget) context() *Context {
	switch {
	case h.tab == helpTabLegend:
		return HelpLegendCtx
	case h.tab == helpTabNews:
		return HelpNewsCtx
	case h.filtering:
		return HelpFilterCtx
	default:
		return HelpCtx
	}
}

// bodyRows is how many body lines fit on the terminal.
func (h helpModalWidget) bodyRows() int {
	if h.height <= 0 {
		return unboundedRows
	}
	return max(h.height-helpChromeRows, helpMinBodyRows)
}

// bodyHeight is the height of the body on every tab. The tab bar sits at the top
// of the card, and a card that changed size under it would move the bar away
// from the reader's eye as they switch tabs, so all tabs share the height of the
// tallest one, capped to what the terminal and helpMaxBodyRows allow. The Keys
// tab counts at its unfiltered length: typing a filter must not shrink the card.
func (h helpModalWidget) bodyHeight(stack []*Context) int {
	tallest := max(len(h.unfilteredKeysLines(stack)), len(h.legendLines()), len(h.newsLines()))
	if h.height <= 0 {
		return tallest
	}
	return min(tallest, h.bodyRows(), h.maxBody)
}

// bodyWidth is the width of the body on every tab, for the same reason as
// bodyHeight: the widest line any tab can show, its hint line included.
func (h helpModalWidget) bodyWidth(stack []*Context) int {
	width := 0
	for _, lines := range [][]string{h.unfilteredKeysLines(stack), h.legendLines(), h.newsLines()} {
		for _, l := range lines {
			width = max(width, lip.Width(l))
		}
	}
	for _, ctx := range []*Context{HelpCtx, HelpFilterCtx, HelpLegendCtx, HelpNewsCtx} {
		width = max(width, lip.Width(renderHints(ctx)))
	}
	if limit := h.maxRowWidth(); limit > 0 {
		width = min(width, limit)
	}
	return width
}

// unfilteredKeysLines is the Keys tab's whole body as it is with no filter typed.
func (h helpModalWidget) unfilteredKeysLines(stack []*Context) []string {
	h.filter, h.cursor = "", 0
	lines, _ := h.keysLines(stack)
	return lines
}

// padBody makes lines exactly height lines of width columns: a short body is
// padded with blank lines, so every tab fills the same card.
func padBody(lines []string, height, width int) []string {
	out := make([]string, height)
	for i := range out {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		out[i] = line + strings.Repeat(" ", max(width-lip.Width(line), 0))
	}
	return out
}

// Update handles a key press over the layer whose context stack is given
// (bottom → top, the help's own contexts excluded). Running a row only reports
// it; the root model closes the help and dispatches the action.
func (h helpModalWidget) Update(msg tea.Msg, stack []*Context) (helpModalWidget, tea.Cmd) {
	kMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return h, nil
	}
	switch {
	case h.tab == helpTabLegend:
		return h.updateScrolling(kMsg, DefaultHelpLegendKeyMap, len(h.legendLines()), stack)
	case h.tab == helpTabNews:
		return h.updateScrolling(kMsg, DefaultHelpNewsKeyMap, len(h.newsLines()), stack)
	case h.filtering:
		return h.updateFilter(kMsg, stack)
	default:
		return h.updateKeys(kMsg, stack)
	}
}

// switchTab moves delta tabs along the bar, wrapping at both ends.
func (h helpModalWidget) switchTab(delta int) helpModalWidget {
	h.tab = helpTab((int(h.tab) + delta + int(helpTabCount)) % int(helpTabCount))
	h.scroll = 0
	return h
}

func (h helpModalWidget) updateKeys(kMsg tea.KeyPressMsg, stack []*Context) (helpModalWidget, tea.Cmd) {
	keys := DefaultHelpKeyMap
	switch {
	case keys.Close.Match(kMsg):
		return h, closeHelpCmd
	case keys.NextTab.Match(kMsg):
		return h.switchTab(1), nil
	case keys.PrevTab.Match(kMsg):
		return h.switchTab(-1), nil
	case keys.Up.Match(kMsg):
		return h.moveCursor(-1, stack), nil
	case keys.Down.Match(kMsg):
		return h.moveCursor(1, stack), nil
	case keys.Run.Match(kMsg):
		return h, h.runCursor(stack)
	case keys.Filter.Match(kMsg):
		h.filtering = true
	}
	return h, nil
}

func (h helpModalWidget) updateFilter(kMsg tea.KeyPressMsg, stack []*Context) (helpModalWidget, tea.Cmd) {
	keys := DefaultHelpFilterKeyMap
	switch {
	case keys.Clear.Match(kMsg):
		h.filter, h.filtering, h.cursor = "", false, 0
	case keys.Up.Match(kMsg):
		return h.moveCursor(-1, stack), nil
	case keys.Down.Match(kMsg):
		return h.moveCursor(1, stack), nil
	case keys.Run.Match(kMsg):
		return h, h.runCursor(stack)
	case kMsg.Code == tea.KeyBackspace:
		runes := []rune(h.filter)
		if len(runes) == 0 {
			h.filtering = false
			break
		}
		h.filter = string(runes[:len(runes)-1])
		h.cursor = 0
	case kMsg.Text != "":
		h.filter += kMsg.Text
		h.cursor = 0
	}
	return h, nil
}

// updateScrolling handles a key press on a tab that only scrolls its lines.
func (h helpModalWidget) updateScrolling(
	kMsg tea.KeyPressMsg, keys HelpLegendKeyMap, lines int, stack []*Context,
) (helpModalWidget, tea.Cmd) {
	last := max(lines-h.bodyHeight(stack), 0)
	switch {
	case keys.Close.Match(kMsg):
		return h, closeHelpCmd
	case keys.NextTab.Match(kMsg):
		return h.switchTab(1), nil
	case keys.PrevTab.Match(kMsg):
		return h.switchTab(-1), nil
	case keys.Up.Match(kMsg):
		h.scroll = max(h.scroll-1, 0)
	case keys.Down.Match(kMsg):
		h.scroll = min(h.scroll+1, last)
	}
	return h, nil
}

// moveCursor moves the Keys cursor by delta rows, staying on a row.
func (h helpModalWidget) moveCursor(delta int, stack []*Context) helpModalWidget {
	n := len(h.rows(stack))
	h.cursor = max(min(h.cursor+delta, n-1), 0)
	return h
}

// runCursor reports the highlighted row to the root model. The help's own key
// is the one row that runs nothing: help is already open.
func (h helpModalWidget) runCursor(stack []*Context) tea.Cmd {
	rows := h.rows(stack)
	if h.cursor >= len(rows) {
		return nil
	}
	raw := rows[h.cursor].rawKey
	if slices.Contains(DefaultBaseKeyMap.Help.Keys(), raw) {
		return nil
	}
	return runActionCmd(raw)
}

// sections are the key sections the filter leaves, in display order.
func (h helpModalWidget) sections(stack []*Context) []helpSection {
	all := helpSections(stack)
	if h.filter == "" {
		return all
	}
	query := strings.ToLower(h.filter)
	var kept []helpSection
	for _, s := range all {
		var entries []helpEntry
		for _, e := range s.entries {
			if e.matches(query) {
				entries = append(entries, e)
			}
		}
		if len(entries) > 0 {
			kept = append(kept, helpSection{title: s.title, entries: entries})
		}
	}
	return kept
}

// rows are the selectable key rows the filter leaves, in display order: what
// the cursor indexes.
func (h helpModalWidget) rows(stack []*Context) []helpEntry {
	var rows []helpEntry
	for _, s := range h.sections(stack) {
		rows = append(rows, s.entries...)
	}
	return rows
}

// matches reports whether the lowercase query occurs in the row's label or key.
func (e helpEntry) matches(query string) bool {
	return strings.Contains(strings.ToLower(e.label), query) ||
		strings.Contains(strings.ToLower(e.key), query) ||
		strings.Contains(strings.ToLower(e.rawKey), query)
}

// render builds the centered help card for the given stack (bottom → top,
// excluding the help's own contexts). The title names the top context.
func (h helpModalWidget) render(stack []*Context) string {
	// The title names the screen the help is over; a context that only adds
	// bindings to that screen (the configured commands) is not a screen.
	top := stack[len(stack)-1]
	for i := len(stack) - 1; i > 0 && stack[i].footerTransparent; i-- {
		top = stack[i-1]
	}

	height, width := h.bodyHeight(stack), h.bodyWidth(stack)
	filterLine := ""
	var body []string
	switch h.tab {
	case helpTabKeys:
		filterLine = h.renderFilterLine()
		body = h.keysBody(stack)
	case helpTabLegend:
		body = h.legendBody(height)
	case helpTabNews:
		body = h.newsBody(height)
	case helpTabCount:
	}

	hint := renderHints(h.context())
	var b strings.Builder
	b.WriteString(h.styles.HelpTitle.Render("Help · " + top.Title()))
	b.WriteString("\n")
	b.WriteString(h.renderTabs())
	b.WriteString("\n\n")
	// The filter line takes its row on every tab, so the body starts at the same
	// place on each.
	b.WriteString(filterLine)
	b.WriteString("\n")
	b.WriteString(strings.Join(padBody(body, height, width), "\n"))
	b.WriteString("\n\n")
	b.WriteString(h.styles.PopupHint.Render(hint) + strings.Repeat(" ", max(width-lip.Width(hint), 0)))
	return h.styles.PopupBorder.Render(b.String())
}

// renderTabs draws the tab bar, the selected tab marked.
func (h helpModalWidget) renderTabs() string {
	tabs := make([]string, helpTabCount)
	for t := range helpTabCount {
		style := h.styles.HelpTab
		if t == h.tab {
			style = h.styles.HelpTabActive
		}
		tabs[t] = style.Render(t.String())
	}
	return strings.Join(tabs, " ")
}

// renderFilterLine draws the Keys tab's filter input, empty while it has no focus.
func (h helpModalWidget) renderFilterLine() string {
	if !h.filtering {
		return ""
	}
	return h.styles.HelpKey.Render("/") + " " + h.styles.HelpLabel.Render(h.filter) + h.styles.HelpKey.Render("▏")
}

// maxRowWidth is the widest a row may be before it is cut, 0 for no limit.
func (h helpModalWidget) maxRowWidth() int {
	if h.width <= 0 {
		return 0
	}
	return max(h.width-helpCardMargin, 1)
}

// keysBody draws the Keys tab's rows, grouped by section, windowed around the
// cursor when the terminal is too short for all of them.
func (h helpModalWidget) keysBody(stack []*Context) []string {
	lines, cursorLine := h.keysLines(stack)
	rows := h.bodyHeight(stack)
	start := min(max(cursorLine-rows/2, 0), max(len(lines)-rows, 0))
	return windowLines(lines, start, rows, h.styles)
}

// keysLines draws the Keys tab's whole body and reports the line the cursor is on.
func (h helpModalWidget) keysLines(stack []*Context) (lines []string, cursorLine int) {
	sections := h.sections(stack)
	if len(sections) == 0 {
		return []string{h.styles.HelpUnavailable.Render("no key matches “" + h.filter + "”")}, 0
	}
	keyW := 0
	for _, s := range sections {
		for _, e := range s.entries {
			keyW = max(keyW, lip.Width(e.key))
		}
	}

	newKeys := h.news.newKeys
	idx := 0
	for i, s := range sections {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, h.styles.HelpSection.Render(s.title))
		for _, e := range s.entries {
			if idx == h.cursor {
				cursorLine = len(lines)
			}
			lines = append(lines, h.renderRow(e, keyW, idx == h.cursor, introducedBy(e, newKeys)))
			idx++
		}
	}
	return lines, cursorLine
}

// renderRow draws one key row: the highlighted one marked, a turned-off action
// dimmed with the reason it is off, a key an unread entry introduces flagged
// with the news mark.
func (h helpModalWidget) renderRow(e helpEntry, keyW int, selected, isNew bool) string {
	marker := "  "
	if selected {
		marker = "▸ "
	}
	label := e.label
	if e.unavailable != "" {
		label += " · " + e.unavailable
	}
	flag := ""
	if isNew {
		flag = " " + newsMark
	}
	if limit := h.maxRowWidth(); limit > 0 {
		label = truncateWidth(label, max(limit-lip.Width(marker)-keyW-lip.Width(helpKeyGap)-lip.Width(flag), 1))
	}
	pad := strings.Repeat(" ", keyW-lip.Width(e.key))
	switch {
	case selected:
		return h.styles.PopupItemFocused.Render(marker + e.key + pad + helpKeyGap + label + flag)
	case e.unavailable != "":
		return h.styles.HelpUnavailable.Render(marker + e.key + pad + helpKeyGap + label + flag)
	default:
		return marker + h.styles.HelpKey.Render(e.key) + pad + helpKeyGap + h.styles.HelpLabel.Render(label) +
			h.styles.NewsMarker.Render(flag)
	}
}

// windowLines returns the rows lines from start, the first or last replaced by
// a scroll indicator when more lie beyond.
func windowLines(lines []string, start, rows int, styles Styles) []string {
	if len(lines) <= rows {
		return lines
	}
	end := min(start+rows, len(lines))
	out := slices.Clone(lines[start:end])
	if start > 0 {
		out[0] = styles.ScrollIndicator.Render("  ↑ more")
	}
	if end < len(lines) {
		out[len(out)-1] = styles.ScrollIndicator.Render("  ↓ more")
	}
	return out
}

// legendBody draws the Legend tab, scrolled to the reader's position.
func (h helpModalWidget) legendBody(rows int) []string {
	lines := h.legendLines()
	start := min(h.scroll, max(len(lines)-rows, 0))
	return windowLines(lines, start, rows, h.styles)
}
