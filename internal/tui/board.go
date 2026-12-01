// Package tui provides the Bubble Tea TUI for mrboard.
package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/mrboard/internal/domain"
)

const minColWidth = 10

// boardLayout is the set of columns the board shows and the rule placing each
// MR in one of them. The phase layout is the team's board; the lane layout is
// one user's point of view (docs/adr/0017). It is a plain value so a Model
// holding it stays comparable.
type boardLayout struct {
	viewer string // set for the lane layout: whose point of view it is
}

var phaseOrder = [4]domain.MRPhase{
	domain.PhaseDraft,
	domain.PhaseNeedsReview,
	domain.PhaseNeedsAuthorAction,
	domain.PhaseReadyToMerge,
}

// phaseLayout places each MR in its phase's column.
func phaseLayout() boardLayout { return boardLayout{} }

// laneLayout places each MR in its lane from username's point of view; an MR
// that does not concern them is left off.
func laneLayout(username string) boardLayout { return boardLayout{viewer: username} }

func (l boardLayout) names() []string {
	if l.viewer == "" {
		names := make([]string, len(phaseOrder))
		for i, p := range phaseOrder {
			names[i] = phaseName(p)
		}
		return names
	}
	names := make([]string, len(domain.Lanes))
	for i, lane := range domain.Lanes {
		names[i] = laneName(lane)
	}
	return names
}

// place returns the index of the column the MR belongs in, and false to leave
// it off the board.
func (l boardLayout) place(mr domain.MergeRequest) (int, bool) {
	if l.viewer == "" {
		for i, p := range phaseOrder {
			if mr.Phase == p {
				return i, true
			}
		}
		return 0, false
	}
	lane, ok := mr.LaneFor(l.viewer)
	if !ok {
		return 0, false
	}
	for i, candidate := range domain.Lanes {
		if candidate == lane {
			return i, true
		}
	}
	return 0, false
}

type boardWidget struct {
	layout       boardLayout
	columns      []columnWidget
	focusedCol   int
	styles       Styles
	iconResolver IssueTypeIconResolver
	keyMatcher   domain.TicketKeyMatcher
	attention    map[domain.MRKey]bool
	width        int
	height       int
}

func newBoardWidget(
	styles Styles, width, height int, iconResolver IssueTypeIconResolver, keyMatcher domain.TicketKeyMatcher,
) boardWidget {
	b := boardWidget{styles: styles, iconResolver: iconResolver, keyMatcher: keyMatcher, width: width, height: height}
	b.SetLayout(phaseLayout())
	return b
}

// SetLayout switches the board's columns. Cards are placed on the next SetMRs;
// focus stays on the same column index, clamped to the new column count. The
// columns are kept when the names are unchanged, so scroll and focus survive
// a refresh.
func (b *boardWidget) SetLayout(l boardLayout) {
	names := l.names()
	same := len(names) == len(b.columns)
	for i := 0; same && i < len(names); i++ {
		same = b.columns[i].name == names[i]
	}
	b.layout = l
	if same {
		return
	}
	active := len(b.columns) == 0 || b.columns[0].active
	widths := columnWidths(b.width, len(names))
	b.columns = make([]columnWidget, len(names))
	for i, name := range names {
		b.columns[i] = newColumnWidget(name, b.styles, widths[i], b.height, b.iconResolver, b.keyMatcher)
		b.columns[i].SetActive(active)
	}
	b.focusedCol = min(b.focusedCol, len(b.columns)-1)
	b.columns[b.focusedCol].SetFocused(true)
}

// SetStyles updates styles on the board, all its columns, and all existing cards.
func (b *boardWidget) SetStyles(s Styles) {
	b.styles = s
	for i := range b.columns {
		b.columns[i].styles = s
		for j := range b.columns[i].cards {
			b.columns[i].cards[j].styles = s
		}
	}
}

// SetActive marks the board as owning keyboard focus (true) or yielding it to
// a panel (false). The focused column's card renders a dimmed highlight when inactive.
func (b *boardWidget) SetActive(v bool) {
	for i := range b.columns {
		b.columns[i].SetActive(v)
	}
}

func (b *boardWidget) SetSize(width, height int) {
	b.width = width
	b.height = height
	widths := columnWidths(width, len(b.columns))
	for i := range b.columns {
		b.columns[i].SetWidth(widths[i])
		b.columns[i].SetHeight(height)
	}
}

// columnWidths distributes totalWidth across n columns evenly, giving the
// remainder pixels to the last column so no space is wasted on the right edge.
func columnWidths(totalWidth, n int) []int {
	base := max(totalWidth/n, minColWidth)
	remainder := max(totalWidth-base*n, 0)
	w := make([]int, n)
	for i := range w {
		w[i] = base
	}
	w[n-1] += remainder
	return w
}

// SetAttention records which MRs need the current user; the next SetMRs marks
// those cards. A nil set marks none.
func (b *boardWidget) SetAttention(keys map[domain.MRKey]bool) { b.attention = keys }

// SetMRs replaces the board's cards and resolves focus from selected rather
// than resetting to the first card, so every caller gets correct selection
// restoration by construction (see docs/adr/0005 "Selection identity").
//
// If selected is still present in mrs, focus follows it — including across
// columns, when its phase or lane changed. Otherwise (merged, closed, or filtered
// out) focus stays in the same column at the same row index, clamped to the
// column's new length, falling back to the first non-empty column if that
// column is now empty. It returns the key of whichever card focus lands on,
// which the caller should store as its new selection.
func (b *boardWidget) SetMRs(mrs []domain.MergeRequest, selected domain.MRKey) domain.MRKey {
	prevCol := b.focusedCol
	prevIdx := b.columns[prevCol].focusIdx

	byColumn := make([][]domain.MergeRequest, len(b.columns))
	for _, mr := range mrs {
		if idx, ok := b.layout.place(mr); ok && idx < len(byColumn) {
			byColumn[idx] = append(byColumn[idx], mr)
		}
	}
	if b.layout.viewer != "" {
		for i := range byColumn {
			slices.SortStableFunc(byColumn[i], func(x, y domain.MergeRequest) int {
				return attentionRank(b.attention[y.Key()]) - attentionRank(b.attention[x.Key()])
			})
		}
	}
	for i := range b.columns {
		b.columns[i].SetCards(byColumn[i])
		for j := range b.columns[i].cards {
			b.columns[i].cards[j].attention = b.attention[b.columns[i].cards[j].mr.Key()]
		}
	}

	for i := range b.columns {
		for j, card := range b.columns[i].cards {
			if card.mr.Key() == selected {
				b.setFocusedCol(i)
				b.columns[i].ClampFocusTo(j)
				return selected
			}
		}
	}

	b.setFocusedCol(prevCol)
	b.columns[prevCol].ClampFocusTo(prevIdx)
	if len(b.columns[prevCol].cards) == 0 {
		b.setInitialFocus()
	}
	if mr := b.FocusedMR(); mr != nil {
		return mr.Key()
	}
	return domain.MRKey{}
}

// attentionRank orders a lane's cards: those needing the viewer come first,
// each group keeping the board's sort.
func attentionRank(attention bool) int {
	if attention {
		return 1
	}
	return 0
}

func (b *boardWidget) setInitialFocus() {
	for i := range b.columns {
		if len(b.columns[i].cards) > 0 {
			b.setFocusedCol(i)
			return
		}
	}
	b.setFocusedCol(0)
}

func (b *boardWidget) setFocusedCol(idx int) {
	b.columns[b.focusedCol].SetFocused(false)
	b.focusedCol = idx
	b.columns[b.focusedCol].SetFocused(true)
}

func (b *boardWidget) MoveLeft() {
	if b.focusedCol > 0 {
		prevIdx := b.columns[b.focusedCol].focusIdx
		b.setFocusedCol(b.focusedCol - 1)
		b.columns[b.focusedCol].ClampFocusTo(prevIdx)
	}
}

func (b *boardWidget) MoveRight() {
	if b.focusedCol < len(b.columns)-1 {
		prevIdx := b.columns[b.focusedCol].focusIdx
		b.setFocusedCol(b.focusedCol + 1)
		b.columns[b.focusedCol].ClampFocusTo(prevIdx)
	}
}

func (b *boardWidget) MoveUp()   { b.columns[b.focusedCol].MoveUp() }
func (b *boardWidget) MoveDown() { b.columns[b.focusedCol].MoveDown() }

func (b *boardWidget) FocusedMR() *domain.MergeRequest {
	return b.columns[b.focusedCol].FocusedMR()
}

func (b boardWidget) Init() tea.Cmd                         { return nil }
func (b boardWidget) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return b, nil }
func (b boardWidget) View() tea.View                        { return tea.NewView(b.render()) }

func (b boardWidget) render() string {
	cols := make([]string, len(b.columns))
	for i := range b.columns {
		cols[i] = b.columns[i].render()
	}
	return lip.JoinHorizontal(lip.Top, cols...)
}
