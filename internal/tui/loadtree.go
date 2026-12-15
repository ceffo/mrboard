package tui

import (
	"fmt"
	"strings"
	"time"

	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
)

// LoadSprint is the sprint a rendered load covers.
type LoadSprint struct {
	Name       string
	Start, End time.Time // End is zero when the tracker does not report it
	// Note names a problem with the sprint read, shown at the end of the header.
	Note string
}

// NewLoadStyles builds the style set for rendering a load outside the board. An
// empty themeName selects the default theme; a mode other than "light" renders
// for a dark background, since a one-shot command has no terminal to query.
func NewLoadStyles(themeName, mode string) Styles {
	return NewStyles(LoadThemeByName(themeName), mode != themeModeLight)
}

// RenderLoad draws a review load as a tree: a header line, one block per group
// carrying its total with an MR line beneath each entry, and footnotes that
// explain the figures (docs/adr/0015, "CLI output layout"). A zero Styles
// renders plain text.
func RenderLoad(load mrsvc.Load, sprint LoadSprint, st Styles) string {
	lines := loadTree(load, sprint, st)
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = l.text
	}
	return strings.Join(texts, "\n") + "\n"
}

// loadTreeLine is one rendered line of the load tree. MR lines also carry the
// plain text of their cells, so a view can restyle the selected one whole, and
// the line they draw and the group they sit in.
type loadTreeLine struct {
	text  string
	plain string // unstyled MR line, without its indent; empty on other lines
	entry *mrsvc.LoadLine
	group loadGroupID // set on MR lines
}

// loadGroupID identifies a load group independently of how its heading
// renders, which changes with its total, the theme and the toggles.
type loadGroupID struct {
	key      string
	catchAll bool
}

// loadTree is the load tree line by line, shared by RenderLoad and the TUI's
// load view so both draw the same tree.
func loadTree(load mrsvc.Load, sprint LoadSprint, st Styles) []loadTreeLine {
	lines := []loadTreeLine{{text: loadHeader(load, sprint, st)}}
	if load.MRCount == 0 {
		lines = append(lines, loadTreeLine{}, loadTreeLine{text: st.LoadNote.Render("No MRs in scope.")})
	}
	columns := loadColumns(load)
	for gi := range load.Groups {
		g := &load.Groups[gi]
		lines = append(lines, loadTreeLine{}, loadTreeLine{text: loadGroupHeading(*g, load, st)})
		lines = append(lines, loadLines(g, load, columns, st)...)
	}
	for i, note := range loadFootnotes(load) {
		if i == 0 {
			lines = append(lines, loadTreeLine{})
		}
		lines = append(lines, loadTreeLine{text: st.LoadNote.Render(note)})
	}
	return lines
}

// loadHeader states the sprint, the MRs in scope and the scope. The count is the
// MRs the total sums, not the lines drawn: in person grouping an MR with no
// approver is counted but sits on no person line.
func loadHeader(load mrsvc.Load, sprint LoadSprint, st Styles) string {
	name := sprint.Name
	if name == "" {
		name = "Sprint"
	}
	parts := []string{st.LoadHeading.Render(name)}
	if dates := sprintDates(sprint); dates != "" {
		parts = append(parts, st.LoadMeta.Render(dates))
	}
	count := fmt.Sprintf("%d %s in scope", load.MRCount, plural(load.MRCount, "MR", "MRs"))
	if load.PopulationCount != load.MRCount {
		count += fmt.Sprintf(" (of %d in the sprint)", load.PopulationCount)
	}
	parts = append(parts, st.LoadMeta.Render(count))
	scope := "all"
	if load.RemainingOnly {
		scope = "remaining only"
	}
	parts = append(parts, st.LoadMeta.Render(scope))
	if sprint.Note != "" {
		parts = append(parts, st.LoadNote.Render("⚠ "+sprint.Note))
	}
	return strings.Join(parts, st.LoadMeta.Render(" · "))
}

func sprintDates(s LoadSprint) string {
	const layout = "Jan 2"
	switch {
	case s.Start.IsZero():
		return ""
	case s.End.IsZero():
		return "from " + s.Start.Format(layout)
	}
	return s.Start.Format(layout) + " – " + s.End.Format(layout)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func loadGroupHeading(g mrsvc.LoadGroup, load mrsvc.Load, st Styles) string {
	name := g.Name
	if g.CatchAll {
		name = "others"
		if load.Group == mrsvc.LoadByTicket {
			name = "(no ticket)"
		}
	}
	return st.LoadHeading.Render(name) + "  " + st.LoadTotal.Render(formatLoadTotal(g.Total)+" lines")
}

// formatLoadTotal marks a total partial, as "1240+", when a summed size was unknown.
func formatLoadTotal(t mrsvc.LoadTotal) string {
	if t.Partial {
		return fmt.Sprintf("%d+", t.Lines)
	}
	return fmt.Sprintf("%d", t.Lines)
}

// loadRow holds the plain text of each column of an MR line, so columns can be
// padded to their widest cell before styling.
type loadRow struct {
	ref, ticket, author, size, bucket, who, state, title string
}

// loadIndent prefixes every MR line of the tree.
const loadIndent = "  "

func newLoadRow(l mrsvc.LoadLine, byTicket bool) loadRow {
	r := loadRow{
		ref:    mrRef(l.MR),
		ticket: l.Ticket,
		author: authorText(l.MR),
		size:   sizeText(l.Size),
		bucket: string(l.Bucket),
		who:    coApproversText(l),
		state:  stateText(l, !byTicket),
		title:  l.MR.Title,
	}
	if byTicket {
		r.who = approversText(l)
	}
	return r
}

// loadColumns returns the widest cell of each column over every group of load, so the
// columns of all groups line up. The title is last and needs no width.
func loadColumns(load mrsvc.Load) loadRow {
	var w loadRow
	for _, g := range load.Groups {
		for _, l := range g.Lines {
			r := newLoadRow(l, load.Group == mrsvc.LoadByTicket)
			w.ref = widest(w.ref, r.ref)
			w.ticket = widest(w.ticket, r.ticket)
			w.author = widest(w.author, r.author)
			w.size = widest(w.size, r.size)
			w.bucket = widest(w.bucket, r.bucket)
			w.who = widest(w.who, r.who)
			w.state = widest(w.state, r.state)
		}
	}
	return w
}

// loadLines renders the MR lines of g, its columns padded to w.
func loadLines(g *mrsvc.LoadGroup, load mrsvc.Load, w loadRow, st Styles) []loadTreeLine {
	if len(g.Lines) == 0 {
		return []loadTreeLine{{text: loadIndent + st.LoadNote.Render("no MRs")}}
	}
	byTicket := load.Group == mrsvc.LoadByTicket
	out := make([]loadTreeLine, 0, len(g.Lines))
	for i, l := range g.Lines {
		r := newLoadRow(l, byTicket)
		cells := []string{st.MRNumberBang.Render(pad(r.ref, w.ref))}
		plain := []string{pad(r.ref, w.ref)}
		if !byTicket {
			cells = append(cells, paint(st.LoadMeta, pad(r.ticket, w.ticket)))
			plain = append(plain, pad(r.ticket, w.ticket))
		}
		cells = append(cells,
			paint(st.CardAuthor, pad(r.author, w.author)),
			st.LoadHeading.Render(padLeft(r.size, w.size)),
			paint(bucketStyle(l.Bucket, st), pad(r.bucket, w.bucket)),
			paint(st.LoadMeta, pad(r.who, w.who)),
			paint(stateStyle(l, byTicket, st), pad(r.state, w.state)),
			st.LoadMeta.Render(r.title),
		)
		plain = append(plain, pad(r.author, w.author), padLeft(r.size, w.size), pad(r.bucket, w.bucket),
			pad(r.who, w.who), pad(r.state, w.state), r.title)
		out = append(out, loadTreeLine{
			text:  strings.TrimRight(loadIndent+strings.Join(cells, "  "), " "),
			plain: strings.TrimRight(strings.Join(plain, "  "), " "),
			entry: &g.Lines[i],
			group: loadGroupID{key: g.Key, catchAll: g.CatchAll},
		})
	}
	return out
}

// paint styles s, leaving a blank cell unstyled so it adds no escape codes.
func paint(style lip.Style, s string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	return style.Render(s)
}

func mrRef(mr domain.MergeRequest) string {
	repo := mr.ProjectPath
	if i := strings.LastIndexByte(repo, '/'); i >= 0 {
		repo = repo[i+1:]
	}
	return fmt.Sprintf("%s!%d", repo, mr.IID)
}

// authorText names the MR's author as "@username", the sign telling it apart from the
// approvers on the same line.
func authorText(mr domain.MergeRequest) string {
	if mr.Author == "" {
		return ""
	}
	return "@" + mr.Author
}

func sizeText(s domain.ReviewSize) string {
	if !s.Known {
		return "?"
	}
	return fmt.Sprintf("%d", s.Lines)
}

// coApproversText lists the other approvers of a person-group line: roster
// members by username, everyone outside the roster as one "+others".
func coApproversText(l mrsvc.LoadLine) string {
	var parts []string
	others := false
	for _, a := range l.CoApprovers() {
		if a.InTeam {
			parts = append(parts, "+"+a.Username)
		} else {
			others = true
		}
	}
	if others {
		parts = append(parts, "+others")
	}
	return strings.Join(parts, " ")
}

// approversText lists every approver of a ticket-group line, ✓ marking those who
// approved.
func approversText(l mrsvc.LoadLine) string {
	parts := make([]string, 0, len(l.Approvers))
	for _, a := range l.Approvers {
		if a.Approved {
			parts = append(parts, "✓"+a.Username)
		} else {
			parts = append(parts, a.Username)
		}
	}
	if len(parts) == 0 {
		return "no approver"
	}
	return strings.Join(parts, " ")
}

// stateText names the MR's state: draft, merged and, in a person group, whether
// the credited approver approved. A ticket group shows approvals per approver.
func stateText(l mrsvc.LoadLine, personal bool) string {
	var parts []string
	if l.Draft {
		parts = append(parts, "draft")
	}
	if l.Merged {
		parts = append(parts, "merged")
	}
	if personal && l.Approved {
		parts = append(parts, "✓ approved")
	}
	return strings.Join(parts, " ")
}

func stateStyle(l mrsvc.LoadLine, byTicket bool, st Styles) lip.Style {
	switch {
	case l.Merged:
		return st.LoadMerged
	case l.Draft:
		return st.LoadDraft
	case !byTicket && l.Approved:
		return st.LoadApproved
	}
	return st.LoadMeta
}

func bucketStyle(b domain.SizeBucket, st Styles) lip.Style {
	switch b {
	case domain.SizeBucketS:
		return st.LoadBucketS
	case domain.SizeBucketM:
		return st.LoadBucketM
	case domain.SizeBucketL:
		return st.LoadBucketL
	case domain.SizeBucketXL:
		return st.LoadBucketXL
	}
	return st.LoadBucketUnknown
}

// loadFootnotes explains the figures that would otherwise mislead: person loads
// that add up to more than the team total, and MRs counted but on no person line.
func loadFootnotes(load mrsvc.Load) []string {
	if load.Group != mrsvc.LoadByPerson {
		return nil
	}
	var notes []string
	sum := 0
	onLine := make(map[domain.MRKey]bool)
	for _, g := range load.Groups {
		sum += g.Total.Lines
		for _, l := range g.Lines {
			onLine[l.MR.Key()] = true
		}
	}
	if sum > load.TeamTotal.Lines {
		notes = append(notes, fmt.Sprintf(
			"Every approver is credited an MR's full size, so person loads add up to more than the team total "+
				"(%s lines, each MR counted once).", formatLoadTotal(load.TeamTotal)))
	}
	if none := load.MRCount - len(onLine); none > 0 {
		notes = append(notes, fmt.Sprintf(
			"%d %s on no person line (no approver, or only excluded ones) — counted in the header and the team total.",
			none, plural(none, "MR is", "MRs are")))
	}
	return notes
}

func widest(cur, s string) string {
	if lip.Width(s) > lip.Width(cur) {
		return s
	}
	return cur
}

func pad(s, like string) string {
	if n := lip.Width(like) - lip.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func padLeft(s, like string) string {
	if n := lip.Width(like) - lip.Width(s); n > 0 {
		return strings.Repeat(" ", n) + s
	}
	return s
}
