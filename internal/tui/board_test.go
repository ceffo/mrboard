package tui

import (
	"strings"
	"testing"

	lip "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
)

func newTestBoard() boardWidget {
	return newBoardWidget(Styles{}, 80, 24, IssueTypeIconResolver{}, domain.NewTicketKeyMatcher(false))
}

// TestBoardWidget_SetMRs_SameIIDDifferentProject_NoCollision is the bug
// TryRestoreFocus had before docs/adr/0005: it matched on IID alone, so two
// MRs from different projects sharing an IID would collide.
func TestBoardWidget_SetMRs_SameIIDDifferentProject_NoCollision(t *testing.T) {
	b := newTestBoard()
	mrA := domain.MergeRequest{ProjectID: 1, IID: 5, Phase: domain.PhaseNeedsReview}
	mrB := domain.MergeRequest{ProjectID: 2, IID: 5, Phase: domain.PhaseNeedsReview}

	selected := b.SetMRs([]domain.MergeRequest{mrA, mrB}, mrB.Key())

	assert.Equal(t, mrB.Key(), selected)
	require.NotNil(t, b.FocusedMR())
	assert.Equal(t, mrB.ProjectID, b.FocusedMR().ProjectID, "must resolve to project 2's MR, not project 1's")
}

// TestBoardWidget_SetMRs_FollowsSelectedAcrossColumns confirms focus follows
// the selected MR when its phase (and therefore its column) changes.
func TestBoardWidget_SetMRs_FollowsSelectedAcrossColumns(t *testing.T) {
	b := newTestBoard()
	mr := domain.MergeRequest{ProjectID: 1, IID: 7, Phase: domain.PhaseNeedsReview}
	selected := b.SetMRs([]domain.MergeRequest{mr}, domain.MRKey{})
	require.Equal(t, mr.Key(), selected)

	moved := mr
	moved.Phase = domain.PhaseReadyToMerge
	selected = b.SetMRs([]domain.MergeRequest{moved}, selected)

	assert.Equal(t, mr.Key(), selected)
	require.NotNil(t, b.FocusedMR())
	assert.Equal(t, domain.PhaseReadyToMerge, b.FocusedMR().Phase, "focus must follow the card to its new column")
}

// A lane is sorted, so jumping from its last card back to its first (or the
// reverse) would hide where the user is in that order: focus stops at the ends.
func TestBoardWidget_MoveUpDown_StopAtLaneEnds(t *testing.T) {
	b := newTestBoard()
	mr1 := domain.MergeRequest{ProjectID: 1, IID: 1, Phase: domain.PhaseNeedsReview}
	mr2 := domain.MergeRequest{ProjectID: 1, IID: 2, Phase: domain.PhaseNeedsReview}
	b.SetMRs([]domain.MergeRequest{mr1, mr2}, domain.MRKey{})
	require.Equal(t, mr1.Key(), b.FocusedMR().Key())

	b.MoveUp()
	assert.Equal(t, mr1.Key(), b.FocusedMR().Key(), "up from the first card stays on it")

	b.MoveDown()
	b.MoveDown()
	assert.Equal(t, mr2.Key(), b.FocusedMR().Key(), "down from the last card stays on it")
}

// TestBoardWidget_SetMRs_AbsentMR_FocusLandsOnCardAtSameIndex covers the
// fallback when the selected MR disappears (merged/closed/filtered) but its
// column still has cards: focus stays at the same row index.
func TestBoardWidget_SetMRs_AbsentMR_FocusLandsOnCardAtSameIndex(t *testing.T) {
	b := newTestBoard()
	mr1 := domain.MergeRequest{ProjectID: 1, IID: 1, Phase: domain.PhaseNeedsReview}
	mr2 := domain.MergeRequest{ProjectID: 1, IID: 2, Phase: domain.PhaseNeedsReview}
	mr3 := domain.MergeRequest{ProjectID: 1, IID: 3, Phase: domain.PhaseNeedsReview}
	selected := b.SetMRs([]domain.MergeRequest{mr1, mr2, mr3}, domain.MRKey{})
	require.Equal(t, mr1.Key(), selected, "initial focus lands on the first card")

	b.MoveDown()
	selected = mr2.Key()

	// mr2 is removed (e.g. merged); mr3 shifts into its row index.
	selected = b.SetMRs([]domain.MergeRequest{mr1, mr3}, selected)

	assert.Equal(t, mr3.Key(), selected, "focus should land on the card that took mr2's index")
}

// TestBoardWidget_SetMRs_AbsentMR_ColumnEmpty_FallsBackToFirstNonEmpty covers
// the fallback when the selected MR's column becomes empty entirely.
func TestBoardWidget_SetMRs_AbsentMR_ColumnEmpty_FallsBackToFirstNonEmpty(t *testing.T) {
	b := newTestBoard()
	mrDraft := domain.MergeRequest{ProjectID: 1, IID: 1, Phase: domain.PhaseDraft}
	mrReview := domain.MergeRequest{ProjectID: 1, IID: 2, Phase: domain.PhaseNeedsReview}
	selected := b.SetMRs([]domain.MergeRequest{mrDraft, mrReview}, domain.MRKey{})
	require.Equal(t, mrDraft.Key(), selected)

	// mrDraft is removed; its column (Draft) becomes empty.
	selected = b.SetMRs([]domain.MergeRequest{mrReview}, selected)

	assert.Equal(t, mrReview.Key(), selected, "expected fallback to the first non-empty column")
}

func columnNames(b boardWidget) []string {
	names := make([]string, len(b.columns))
	for i, c := range b.columns {
		names[i] = c.name
	}
	return names
}

func TestBoardWidget_LaneLayout_PlacesByPointOfView(t *testing.T) {
	const me, other = "me", "other"
	mine := domain.MergeRequest{
		ProjectID: 1, IID: 1, Author: me, Phase: domain.PhaseNeedsReview,
		Reviewers: []domain.ReviewerInfo{{Username: other}},
	}
	toReview := domain.MergeRequest{
		ProjectID: 1, IID: 2, Author: other, Phase: domain.PhaseNeedsReview,
		Reviewers: []domain.ReviewerInfo{{Username: me}},
	}
	unrelated := domain.MergeRequest{ProjectID: 1, IID: 3, Author: other, Phase: domain.PhaseNeedsReview}
	b := newTestBoard()

	b.SetLayout(laneLayout(me))
	b.SetMRs([]domain.MergeRequest{mine, toReview, unrelated}, toReview.Key())

	assert.Equal(t, []string{"Working", "Rework", "Waiting for Reviews", "Reviewing", "Approved"},
		columnNames(b))
	require.Len(t, b.columns[3].cards, 1)
	assert.Equal(t, toReview.Key(), b.columns[3].cards[0].mr.Key())
	require.Len(t, b.columns[2].cards, 1)
	assert.Equal(t, mine.Key(), b.columns[2].cards[0].mr.Key())
	assert.Equal(t, 3, b.focusedCol, "focus follows the selected MR into its lane")
}

func TestBoardWidget_LaneLayout_AttentionCardsComeFirst(t *testing.T) {
	const me = "me"
	reviewed := domain.MergeRequest{
		ProjectID: 1, IID: 1, Author: "a", Phase: domain.PhaseNeedsAuthorAction,
		Reviewers: []domain.ReviewerInfo{{Username: me, State: domain.ReviewerCommented}},
	}
	awaiting := domain.MergeRequest{
		ProjectID: 1, IID: 2, Author: "b", Phase: domain.PhaseNeedsReview,
		Reviewers: []domain.ReviewerInfo{{Username: me, State: domain.ReviewerReReviewRequested}},
	}
	b := newTestBoard()
	b.SetLayout(laneLayout(me))
	b.SetAttention(map[domain.MRKey]bool{awaiting.Key(): true})

	b.SetMRs([]domain.MergeRequest{reviewed, awaiting}, domain.MRKey{})

	require.Len(t, b.columns[3].cards, 2)
	assert.Equal(t, awaiting.Key(), b.columns[3].cards[0].mr.Key(), "the review I owe sorts above one I am done with")
	assert.Equal(t, reviewed.Key(), b.columns[3].cards[1].mr.Key())
}

func TestBoardWidget_SetLayout_BackToPhasesClampsFocus(t *testing.T) {
	b := newTestBoard()
	b.SetLayout(laneLayout("me"))
	b.setFocusedCol(4)

	b.SetLayout(phaseLayout())

	assert.Len(t, b.columns, 4)
	assert.Equal(t, 3, b.focusedCol)
	assert.True(t, b.columns[3].focused)
}

func TestBoardWidget_LaneLayout_TitlesFitNarrowColumns(t *testing.T) {
	b := newBoardWidget(
		NewStyles(LoadThemeByName("default"), true), 100, 24,
		IssueTypeIconResolver{}, domain.NewTicketKeyMatcher(false),
	)
	b.SetLayout(laneLayout("me"))

	for i, c := range b.columns {
		for _, line := range strings.Split(c.render(), "\n") {
			assert.LessOrEqual(t, lip.Width(line), c.width, "column %d (%s) overflows its width", i, c.name)
		}
	}
}
