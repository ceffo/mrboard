package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/mrboard/internal/domain"
)

// nbsp is U+00A0 NO-BREAK SPACE. Using an integer constant keeps the source
// free of non-ASCII bytes so no editor or tool can normalize it.
const nbsp rune = 0x00A0

const (
	cardBorderAndPad = 4 // 1 border + 1 padding on each side
	minInnerWidth    = 8
	minEllipsisWidth = 3
	cardTitleLines   = 3

	detailedMergeStatusMergeable = "mergeable"
)

// The glyphs a card draws. Every symbol on a card is declared here so the help's
// Legend can cover it (TestLegend_EveryCardGlyphHasAnEntry), and none is drawn
// inline (TestLegend_CardDrawsNoGlyphOutsideItsGlyphConstants).
const (
	glyphWaiting          = "⏳" // the author owes a reply; a required approver has not started
	glyphReady            = "✅" // ready to merge
	glyphCommented        = "💬" // a reviewer left comments
	glyphReReview         = "🔄" // review was asked for again
	glyphApproved         = "✓"
	glyphChangesRequested = "✋" // a reviewer asked for changes
)

// withWait appends how long a card's person has been waited on to their name:
// "alex ⏳ 2d".
func withWait(name, glyph string, d time.Duration) string {
	return name + " " + glyph + " " + withNBSP(domain.FormatDuration(d))
}

type cardWidget struct {
	mr            domain.MergeRequest
	styles        Styles
	iconResolver  IssueTypeIconResolver
	keyMatcher    domain.TicketKeyMatcher
	focused       bool
	focusInactive bool // focused but board does not own the keyboard (detail panel open)
	width         int
}

func newCardWidget(
	mr domain.MergeRequest, styles Styles, width int,
	iconResolver IssueTypeIconResolver, keyMatcher domain.TicketKeyMatcher,
) cardWidget {
	return cardWidget{mr: mr, styles: styles, width: width, iconResolver: iconResolver, keyMatcher: keyMatcher}
}

func (c *cardWidget) SetFocused(v bool)       { c.focused = v }
func (c *cardWidget) SetFocusInactive(v bool) { c.focusInactive = v }
func (c *cardWidget) SetWidth(w int)          { c.width = w }

func (c cardWidget) Init() tea.Cmd                         { return nil }
func (c cardWidget) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return c, nil }
func (c cardWidget) View() tea.View                        { return tea.NewView(c.render()) }

// measureHeight returns the number of lines this card would occupy at width w
// without constructing the full styled string. Mirrors the line-counting logic
// in render() — kept in sync whenever render() adds/removes rawLines entries.
func (c cardWidget) measureHeight(w int) int {
	innerWidth := max(w-cardBorderAndPad, minInnerWidth)
	now := time.Now()

	nTitle := len(wrapLines(c.mr.Title, innerWidth, cardTitleLines))
	nPills := len(c.wrapPills(now, innerWidth))
	nTicket := 0
	if c.keyMatcher.ExtractFromTitle(c.mr.Title) != "" {
		nTicket = 1
	}

	// line1(1) + line2(1) + ticket(nTicket) + blank(1) + title(nTitle) + blank(1) + pills(nPills) + border top+bottom(2)
	return 6 + nTitle + nPills + nTicket
}

func (c cardWidget) render() string {
	innerWidth := max(c.width-cardBorderAndPad, minInnerWidth)

	now := time.Now()

	// Line 1: assignee (+ waiting/ready indicator) left · open duration right.
	// Duration spaces are replaced with NBSP so lipgloss won't word-wrap within them.
	authorLabel := c.mr.DisplayAssignee()
	switch {
	case c.mr.Phase == domain.PhaseNeedsAuthorAction && !c.mr.WaitingSince.IsZero():
		authorLabel = withWait(authorLabel, glyphWaiting, now.Sub(c.mr.WaitingSince))
	case c.mr.Phase == domain.PhaseReadyToMerge && !c.mr.ReadyToMergeSince.IsZero():
		authorLabel = withWait(authorLabel, glyphReady, now.Sub(c.mr.ReadyToMergeSince))
	}

	var openDur time.Duration
	base := c.mr.NonDraftSince
	if base.IsZero() {
		base = c.mr.CreatedAt
	}
	if !base.IsZero() {
		openDur = now.Sub(base)
	}

	rawLines := []string{c.renderLine1(authorLabel, openDur, innerWidth)}
	rawLines = append(rawLines, c.renderLine2(innerWidth))
	if line3 := c.renderLine3(); line3 != "" {
		rawLines = append(rawLines, line3)
	}
	rawLines = append(rawLines, "") // blank line before title
	titleWidth := innerWidth
	titleStyle := c.titleStyle()
	for _, tl := range wrapLines(c.mr.Title, titleWidth, cardTitleLines) {
		if w := lip.Width(tl); w < innerWidth {
			tl += strings.Repeat(" ", innerWidth-w)
		}
		rawLines = append(rawLines, titleStyle.Render(tl))
	}
	rawLines = append(rawLines, "") // blank line after title

	rawLines = append(rawLines, c.wrapPills(now, innerWidth)...)

	// Each line is clamped to exactly innerWidth display cols: truncate if over,
	// pad with spaces if under. This keeps the card a fixed width without using
	// Width() on the card style (which triggers lipgloss word-wrap).
	padded := make([]string, len(rawLines))
	for i, l := range rawLines {
		w := lip.Width(l)
		if w > innerWidth {
			l = lip.NewStyle().MaxWidth(innerWidth).Render(l)
			w = lip.Width(l)
		}
		if w < innerWidth {
			l += strings.Repeat(" ", innerWidth-w)
		}
		padded[i] = l
	}
	if c.focused && !c.focusInactive {
		for i, l := range padded {
			padded[i] = fillBackground(l, c.styles.CardFocusedBg)
		}
	}

	style := c.styles.Card
	switch {
	case c.focused && c.focusInactive:
		style = c.styles.CardFocusedInactive
	case c.focused:
		style = c.styles.CardFocused
	}
	// No Width() — manual per-line padding above keeps the card at a consistent
	// width. Using Width() here enables lipgloss word-wrap which breaks the layout.
	return style.Render(strings.Join(padded, "\n"))
}

// fillBackground paints bg behind every cell of line, styled spans included.
// A styled span ends with an SGR reset, which would also clear an outer
// background, so the background is re-opened after each reset.
func fillBackground(line string, bg lip.Style) string {
	open, _, found := strings.Cut(bg.Render("x"), "x")
	if !found || open == "" {
		return line
	}
	for _, reset := range []string{"\x1b[0m", "\x1b[m"} {
		line = strings.ReplaceAll(line, reset, reset+open)
	}
	return open + line + "\x1b[m"
}

// renderLine1 builds the first card line: author left, duration right.
func (c cardWidget) renderLine1(authorLabel string, openDur time.Duration, width int) string {
	rightRendered := ""
	rightW := 0
	if openDur > 0 {
		openLabel := withNBSP(domain.FormatDuration(openDur))
		rightRendered = c.durationStyle(openDur).Render(openLabel)
		rightW = lip.Width(rightRendered)
	}

	// Reserve 1-char gap so author and duration never run together.
	sep := 0
	if rightW > 0 {
		sep = 1
	}
	availAuthorW := max(width-rightW-sep, 0)
	authorTrunc := truncateWidth(authorLabel, availAuthorW)
	authorStyled := c.styles.CardAuthor.Render(authorTrunc)
	authorW := lip.Width(authorStyled)

	pad := width - authorW - rightW
	if pad < 0 {
		pad = 0
	}
	return authorStyled + strings.Repeat(" ", pad) + rightRendered
}

// iconDisplayCols is the target display width for JIRA issue type icons.
// All default icons are 2-wide emoji; user-configured 1-wide text icons are
// padded to this width so the key always starts at the same column.
const iconDisplayCols = 2

// renderLine3 builds the optional JIRA line: icon + issue key.
// Returns "" when the MR title contains no extractable JIRA key.
// Uses 🎫 as a loading placeholder until IssueType is populated.
func (c cardWidget) renderLine3() string {
	key := c.keyMatcher.ExtractFromTitle(c.mr.Title)
	if key == "" {
		return ""
	}
	icon := c.iconResolver.Resolve(c.mr.IssueType)
	if lip.Width(icon) < iconDisplayCols {
		icon += " "
	}
	return c.styles.CardMeta.Render(icon + " " + key)
}

// renderLine2 builds the second card line: !IID + last path segment of ProjectPath.
func (c cardWidget) renderLine2(_ int) string {
	mrRef := c.styles.MRNumberBang.Render("!") +
		c.styles.CardMeta.Render(fmt.Sprintf("%d", c.mr.IID))

	repoName := c.mr.ProjectPath
	if i := strings.LastIndex(repoName, "/"); i >= 0 {
		repoName = repoName[i+1:]
	}
	return mrRef + c.styles.CardMeta.Render(" "+repoName)
}

// titleStyle returns the appropriate style for the card title.
// Cards in the Approved column are colored green when GitLab says the MR is
// mergeable, or red when something still blocks the merge.
func (c cardWidget) titleStyle() lip.Style {
	if c.mr.Phase == domain.PhaseReadyToMerge {
		if c.mr.DetailedMergeStatus == detailedMergeStatusMergeable {
			return c.styles.CardTitleMergeable
		}
		return c.styles.CardTitleBlocked
	}
	return c.styles.CardTitle
}

// durationStyle picks the appropriate style based on how old the MR is.
func (c cardWidget) durationStyle(dur time.Duration) lip.Style {
	switch {
	case c.styles.LifetimeError > 0 && dur >= c.styles.LifetimeError:
		return c.styles.DurationUrgent
	case c.styles.LifetimeWarn > 0 && dur >= c.styles.LifetimeWarn:
		return c.styles.DurationWarning
	default:
		return c.styles.DurationOk
	}
}

// renderPills returns each reviewer pill as a separately styled string.
// Approvers are listed before plain reviewers; NotStarted reviewers are omitted.
func (c cardWidget) renderPills(now time.Time) []string {
	if len(c.mr.Reviewers) == 0 {
		return nil
	}
	// Stable two-pass sort: approvers first, then plain reviewers.
	sorted := make([]domain.ReviewerInfo, 0, len(c.mr.Reviewers))
	for _, r := range c.mr.Reviewers {
		if r.IsApprover {
			sorted = append(sorted, r)
		}
	}
	for _, r := range c.mr.Reviewers {
		if !r.IsApprover {
			sorted = append(sorted, r)
		}
	}
	parts := make([]string, 0, len(sorted))
	for _, r := range sorted {
		parts = append(parts, c.renderPill(r, now))
	}
	return parts
}

func (c cardWidget) renderPill(r domain.ReviewerInfo, now time.Time) string {
	icon := reviewerIcon(r.State, r.IsApprover)
	displayName := c.renderReviewerUsername(r)
	ps := pillStyle(r.State, c.styles)
	var rendered strings.Builder
	rendered.WriteString(c.styles.PillBracket.Render("["))
	rendered.WriteString(displayName)
	if icon != "" {
		rendered.WriteString(" ")
		rendered.WriteString(ps.Render(icon))
	}
	if showWaitingDuration(r) {
		duration := withNBSP(domain.FormatDuration(now.Sub(r.WaitingSince)))
		rendered.WriteString(" ")
		rendered.WriteString(ps.Render(duration))
	}
	rendered.WriteString(c.styles.PillBracket.Render("]"))
	return rendered.String()
}

// showWaitingDuration reports whether a reviewer pill should display its
// waiting duration. Basic reviewers are not held to a review SLA in
// mrboard's domain model, so a not-started or re-review-requested basic
// reviewer shows no duration even though WaitingSince is populated.
func showWaitingDuration(r domain.ReviewerInfo) bool {
	if r.WaitingSince.IsZero() {
		return false
	}
	if r.IsApprover {
		return true
	}
	return r.State != domain.ReviewerNotStarted && r.State != domain.ReviewerReReviewRequested
}

func pillStyle(state domain.ReviewerState, styles Styles) lip.Style {
	switch state {
	case domain.ReviewerNotStarted:
		return styles.PillNotStarted
	case domain.ReviewerCommented:
		return styles.PillCommented
	case domain.ReviewerReReviewRequested:
		return styles.PillReReview
	case domain.ReviewerApproved:
		return styles.PillApproved
	case domain.ReviewerRequestedChanges:
		return styles.PillRequestedChanges
	default:
		return styles.CardMeta
	}
}

func (c cardWidget) renderReviewerUsername(r domain.ReviewerInfo) string {
	if r.Username == "" {
		return c.styles.ErrorMsg.Render("<unknown>")
	}
	nameStyle := c.styles.ReviewerName
	if r.IsApprover {
		nameStyle = c.styles.ApproverName
	}
	return nameStyle.Render("@" + r.Username)
}

// wrapPills lays out reviewer pills into lines that each fit within width columns,
// followed by an approval count line when an approvers rule is present.
func (c cardWidget) wrapPills(now time.Time, width int) []string {
	pills := c.renderPills(now)
	var lines []string
	if len(pills) > 0 {
		line := ""
		lineW := 0
		for i, p := range pills {
			pW := lip.Width(p)
			if lineW == 0 {
				line = p
				lineW = pW
			} else if lineW+1+pW <= width {
				line += " " + p
				lineW += 1 + pW
			} else {
				lines = append(lines, line)
				line = p
				lineW = pW
			}
			if i == len(pills)-1 {
				lines = append(lines, line)
			}
		}
	}

	return lines
}

// reviewerIcon returns the pill glyph for a reviewer's state. The hourglass
// (waiting-for-review) icon is scoped to approvers: basic reviewers are not
// held to a review SLA in mrboard's domain model, so a not-started basic
// reviewer gets no icon at all.
func reviewerIcon(s domain.ReviewerState, isApprover bool) string {
	switch s {
	case domain.ReviewerNotStarted:
		if !isApprover {
			return ""
		}
		return glyphWaiting
	case domain.ReviewerCommented:
		return glyphCommented
	case domain.ReviewerReReviewRequested:
		return glyphReReview
	case domain.ReviewerApproved:
		return glyphApproved
	case domain.ReviewerRequestedChanges:
		return glyphChangesRequested
	default:
		return "?"
	}
}

// withNBSP replaces every ASCII space in s with U+00A0 NO-BREAK SPACE so that
// lipgloss does not word-wrap within formatted duration strings like "3y 10mo".
func withNBSP(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' {
			return nbsp
		}
		return r
	}, s)
}

// wrapLines wraps s into at most maxLines lines of width display columns,
// breaking at word boundaries. The final line is hard-truncated with "…"
// if content remains after maxLines.
func wrapLines(s string, width, maxLines int) []string {
	if width <= 0 || maxLines <= 0 {
		return []string{""}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{truncateWidth(s, width)}
	}
	var lines []string
	for len(words) > 0 {
		if len(lines) == maxLines-1 {
			lines = append(lines, truncateWidth(strings.Join(words, " "), width))
			return lines
		}
		line := ""
		splitAt := 0
		for i, w := range words {
			candidate := line
			if candidate != "" {
				candidate += " "
			}
			candidate += w
			if lip.Width(candidate) <= width {
				line = candidate
				splitAt = i + 1
			} else {
				break
			}
		}
		if splitAt == 0 {
			lines = append(lines, truncateWidth(strings.Join(words, " "), width))
			return lines
		}
		lines = append(lines, line)
		words = words[splitAt:]
	}
	return lines
}

// truncateWidth truncates s to fit within maxWidth display columns using
// lip.Width for correct wide-character (emoji, CJK) measurement.
func truncateWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lip.Width(s) <= maxWidth {
		return s
	}
	if maxWidth <= minEllipsisWidth {
		var result strings.Builder
		w := 0
		for _, r := range s {
			rw := lip.Width(string(r))
			if w+rw > maxWidth {
				break
			}
			result.WriteString(string(r))
			w += rw
		}
		return result.String()
	}
	runes := []rune(s)
	for i := len(runes) - 1; i >= 0; i-- {
		candidate := string(runes[:i]) + "..."
		if lip.Width(candidate) <= maxWidth {
			return candidate
		}
	}
	return "..."
}
