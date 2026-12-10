package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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
	// helpCardChromeRows is the card's height outside its body: border, title,
	// tab bar, filter line, the blank lines and the hint.
	helpCardChromeRows = 8
	// helpCardChromeCols is the card's width outside its body: border and padding.
	helpCardChromeCols = 4
	// helpScreenMarginRows is the height the card leaves free on a short terminal.
	helpScreenMarginRows = 4
	// helpCardMargin is the width the card's border, padding and the overlay's
	// own margin take from the terminal.
	helpCardMargin = 8
	// helpScreenShare is the share of the terminal the card takes along each
	// axis: half its height and half its width, so the card keeps the
	// terminal's aspect ratio.
	helpScreenShare = 2
	// helpMinBodyRows is the fewest body rows the card keeps on a short terminal.
	helpMinBodyRows = 6
	// helpKeyGap separates a row's key from its label.
	helpKeyGap = "  "
	// helpColumnGap separates two columns of the Keys tab.
	helpColumnGap = "    "
	// unboundedRows is the body height on a terminal whose size is not known yet.
	unboundedRows = 1 << 30
)

// helpModalWidget is the '?' help: a tab bar over the key list, the legend or
// the changelog. It owns the tab, the scroll position and the filter being
// typed; whether it is open belongs to the root model, which hands it the
// context stack of the layer the help was opened over.
type helpModalWidget struct {
	styles       Styles
	iconResolver IssueTypeIconResolver // resolves the card's issue-type icons for the legend
	width        int                   // terminal width, the card takes a share of it
	height       int
	news         newsFeed // the changelog: the What's new tab, and the keys it marks on the Keys tab

	tab       helpTab
	page      int    // Keys: the page of columns shown
	scroll    int    // Legend and What's new: first visible line
	filter    string // Keys: the filter text
	filtering bool   // Keys: the filter input has focus
}

func newHelpModalWidget(styles Styles, iconResolver IssueTypeIconResolver) helpModalWidget {
	return helpModalWidget{styles: styles, iconResolver: iconResolver}
}

// SetStyles updates the modal's style set.
func (h *helpModalWidget) SetStyles(s Styles) { h.styles = s }

// SetNews hands the widget the changelog it shows.
func (h *helpModalWidget) SetNews(f newsFeed) { h.news = f }

// SetSize records the terminal size the card is sized from.
func (h *helpModalWidget) SetSize(w, ht int) { h.width, h.height = w, ht }

// opened returns the widget as it is when the help is opened: on its first
// page, with no filter, on the Keys tab, or on What's new while it has unread
// entries.
func (h helpModalWidget) opened() helpModalWidget {
	h.tab, h.page, h.scroll, h.filter, h.filtering = helpTabKeys, 0, 0, "", false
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

// bodyRows is the height of the body on every tab. The tab bar sits at the top
// of the card, and a card that changed size under it would move the bar away
// from the reader's eye as they switch tabs, so the body takes its height from
// the terminal alone: half of it, never fewer than helpMinBodyRows unless the
// terminal is too short for that.
func (h helpModalWidget) bodyRows() int {
	if h.height <= 0 {
		return unboundedRows
	}
	share := h.height/helpScreenShare - helpCardChromeRows
	room := h.height - helpCardChromeRows - helpScreenMarginRows
	return max(min(max(share, helpMinBodyRows), room), 1)
}

// bodyHeight is the body's height: bodyRows on a sized terminal, the tallest
// tab's height on an unsized one.
func (h helpModalWidget) bodyHeight(stack []*Context) int {
	if h.height > 0 {
		return h.bodyRows()
	}
	h.filter = ""
	return max(len(h.keysLines(stack)), len(h.legendLines()), len(h.newsLines()))
}

// bodyWidth is the width of the body on every tab, for the same reason as
// bodyRows: half the terminal, widened to the widest Legend line and hint, which
// do not wrap, and capped to the terminal.
func (h helpModalWidget) bodyWidth() int {
	width := 0
	for _, l := range h.legendLines() {
		width = max(width, lip.Width(l))
	}
	for _, ctx := range []*Context{HelpCtx, HelpFilterCtx, HelpLegendCtx, HelpNewsCtx} {
		width = max(width, lip.Width(renderHints(ctx)))
	}
	if h.width <= 0 {
		return max(width, newsTextWidth)
	}
	width = max(width, h.width/helpScreenShare-helpCardChromeCols)
	return min(width, h.maxRowWidth())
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
// (bottom → top, the help's own contexts excluded).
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
	h.scroll, h.page = 0, 0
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
	case keys.PrevPage.Match(kMsg):
		return h.turnPage(-1, stack), nil
	case keys.NextPage.Match(kMsg):
		return h.turnPage(1, stack), nil
	case keys.Filter.Match(kMsg):
		h.filtering = true
	}
	return h, nil
}

func (h helpModalWidget) updateFilter(kMsg tea.KeyPressMsg, stack []*Context) (helpModalWidget, tea.Cmd) {
	keys := DefaultHelpFilterKeyMap
	switch {
	case keys.Clear.Match(kMsg):
		h.filter, h.filtering, h.page = "", false, 0
	case keys.PrevPage.Match(kMsg):
		return h.turnPage(-1, stack), nil
	case keys.NextPage.Match(kMsg):
		return h.turnPage(1, stack), nil
	case kMsg.Code == tea.KeyBackspace:
		runes := []rune(h.filter)
		if len(runes) == 0 {
			h.filtering = false
			break
		}
		h.filter = string(runes[:len(runes)-1])
		h.page = 0
	case kMsg.Text != "":
		h.filter += kMsg.Text
		h.page = 0
	}
	return h, nil
}

// turnPage moves the Keys tab delta pages, staying on a page.
func (h helpModalWidget) turnPage(delta int, stack []*Context) helpModalWidget {
	n := len(h.keysPages(stack))
	h.page = max(min(h.page+delta, n-1), 0)
	return h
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

	height, width := h.bodyHeight(stack), h.bodyWidth()
	filterLine := ""
	var body []string
	switch h.tab {
	case helpTabKeys:
		pages := h.keysPages(stack)
		page := min(h.page, len(pages)-1)
		filterLine = h.renderFilterLine(page, len(pages), width)
		body = pages[page]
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
	b.WriteString(filterLine + strings.Repeat(" ", max(width-lip.Width(filterLine), 0)))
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

// renderFilterLine draws the Keys tab's filter input, empty while it has no
// focus, and the page indicator at its right end while the keys take several pages.
func (h helpModalWidget) renderFilterLine(page, pages, width int) string {
	left := ""
	if h.filtering {
		left = h.styles.HelpKey.Render("/") + " " + h.styles.HelpLabel.Render(h.filter) + h.styles.HelpKey.Render("▏")
	}
	if pages <= 1 {
		return left
	}
	right := h.styles.ScrollIndicator.Render("page " + strconv.Itoa(page+1) + "/" + strconv.Itoa(pages))
	return left + strings.Repeat(" ", max(width-lip.Width(left)-lip.Width(right), 1)) + right
}

// maxRowWidth is the widest a row may be before it is cut, 0 for no limit.
func (h helpModalWidget) maxRowWidth() int {
	if h.width <= 0 {
		return 0
	}
	return max(h.width-helpCardMargin, 1)
}

// keysPages lays the Keys tab out as pages of columns across the body:
// sections flow down a column and on into the next, newspaper style, and the
// columns that do not fit across the card go to the next page. A section that
// does not fit below the previous one carries on in the next column under its
// title again; a row and its wrapped reason stay together.
func (h helpModalWidget) keysPages(stack []*Context) [][]string {
	height, width := h.bodyHeight(stack), h.bodyWidth()
	sections := h.sections(stack)
	if len(sections) == 0 {
		return [][]string{{h.styles.HelpUnavailable.Render("no key matches “" + h.filter + "”")}}
	}

	// The key column and the column width come from the unfiltered list, so the
	// grid keeps its columns while a filter is typed. A turned-off action's
	// reason does not widen the column: it wraps under its row.
	all := helpSections(stack)
	keyW, colW := 0, 0
	for _, s := range all {
		colW = max(colW, lip.Width(s.title))
		for _, e := range s.entries {
			keyW = max(keyW, lip.Width(e.key))
		}
	}
	for _, s := range all {
		for _, e := range s.entries {
			colW = max(colW, keyW+lip.Width(helpKeyGap)+lip.Width(e.label)+lip.Width(h.entryFlag(e)))
		}
	}
	gapW := lip.Width(helpColumnGap)
	perPage := max((width+gapW)/(colW+gapW), 1)
	colW = (width - gapW*(perPage-1)) / perPage

	blocks := make([][][]string, len(sections))
	lines := 0
	for i, s := range sections {
		blocks[i] = make([][]string, len(s.entries))
		for j, e := range s.entries {
			blocks[i][j] = h.renderRow(e, keyW, colW)
			lines += len(blocks[i][j])
		}
		lines += 2
	}
	title := func(t string) string { return h.styles.HelpSection.Render(t) }
	// Columns are balanced: as short as lets the keys fit across the card, so a
	// tall card spreads them over its width rather than down one column. A
	// height that keeps every section whole wins over a shorter one that splits
	// one.
	colH := height
	for _, whole := range []bool{true, false} {
		if colH < height {
			break
		}
		for try := max(lines/perPage, 1); try < height; try++ {
			columns, split := flowColumns(sections, blocks, try, title)
			if len(columns) <= perPage && (!whole || !split) {
				colH = try
				break
			}
		}
	}
	columns, _ := flowColumns(sections, blocks, colH, title)
	var pages [][]string
	for start := 0; start < len(columns); start += perPage {
		pages = append(pages, joinColumns(columns[start:min(start+perPage, len(columns))], height, colW))
	}
	return pages
}

// flowColumns pours the sections into columns of at most height lines, and
// reports whether a section had to carry on into a second column. rows holds
// each entry's drawn lines, which stay together in one column.
func flowColumns(
	sections []helpSection, rows [][][]string, height int, title func(string) string,
) (columns [][]string, split bool) {
	var col []string
	flush := func() {
		if len(col) > 0 {
			columns = append(columns, col)
			col = nil
		}
	}
	for i, s := range sections {
		if len(col) > 0 {
			// A blank line, the title and the first row must fit below the
			// previous section; the rest carries on in the next column.
			if len(col)+2+len(rows[i][0]) > height {
				flush()
			} else {
				col = append(col, "")
			}
		}
		col = append(col, title(s.title))
		for _, r := range rows[i] {
			if len(col) > 1 && len(col)+len(r) > height {
				flush()
				col = append(col, title(s.title))
				split = true
			}
			col = append(col, r...)
		}
	}
	flush()
	return columns, split
}

// joinColumns sets columns side by side, each padded to width, as height lines.
func joinColumns(columns [][]string, height, width int) []string {
	lines := make([]string, height)
	for i := range lines {
		cells := make([]string, len(columns))
		for c, col := range columns {
			if i < len(col) {
				cells[c] = col[i]
			}
			cells[c] += strings.Repeat(" ", max(width-lip.Width(cells[c]), 0))
		}
		lines[i] = strings.TrimRight(strings.Join(cells, helpColumnGap), " ")
	}
	return lines
}

// keysLines is the Keys tab's whole body in one column, the height an unsized
// terminal gives the card.
func (h helpModalWidget) keysLines(stack []*Context) []string {
	var lines []string
	for i, s := range h.sections(stack) {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, s.title)
		for range s.entries {
			lines = append(lines, "")
		}
	}
	return lines
}

// entryFlag is the news mark after a key an unread entry introduces.
func (h helpModalWidget) entryFlag(e helpEntry) string {
	if introducedBy(e, h.news.newKeys) {
		return " " + newsMark
	}
	return ""
}

// renderRow draws one key row in a column width wide: a key an unread entry
// introduces flagged with the news mark, a turned-off action dimmed with the
// reason it is off wrapped under its label.
func (h helpModalWidget) renderRow(e helpEntry, keyW, width int) []string {
	flag := h.entryFlag(e)
	labelW := max(width-keyW-lip.Width(helpKeyGap), 1)
	pad := strings.Repeat(" ", max(keyW-lip.Width(e.key), 0))
	if e.unavailable == "" {
		label := truncateWidth(e.label, max(labelW-lip.Width(flag), 1))
		return []string{h.styles.HelpKey.Render(e.key) + pad + helpKeyGap + h.styles.HelpLabel.Render(label) +
			h.styles.NewsMarker.Render(flag)}
	}
	indent := strings.Repeat(" ", keyW+lip.Width(helpKeyGap))
	wrapped := strings.Split(ansi.Wrap(e.label+flag+" · "+e.unavailable, labelW, "."), "\n")
	lines := make([]string, len(wrapped))
	for i, w := range wrapped {
		lead := indent
		if i == 0 {
			lead = e.key + pad + helpKeyGap
		}
		lines[i] = h.styles.HelpUnavailable.Render(lead + w)
	}
	return lines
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
