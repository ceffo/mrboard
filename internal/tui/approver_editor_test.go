package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

const (
	editorTestApprover = "alice"
	editorTestOther    = "bob"
	editorTestAuthor   = "carol"
	editorTestRepo     = "org/alpha"
)

func focusedMR() domain.MergeRequest {
	mr := domain.MergeRequest{
		ID: 1, IID: 10, ProjectID: 100, Author: editorTestAuthor, ProjectPath: editorTestRepo,
		Title:     "feat(OD-1): change",
		Reviewers: []domain.ReviewerInfo{{Username: editorTestApprover}},
	}
	mr.SetManagedApprovers([]string{editorTestApprover})
	return mr
}

func siblingMR(iid int, approverUsernames ...string) domain.MergeRequest {
	reviewers := make([]domain.ReviewerInfo, len(approverUsernames))
	for i, u := range approverUsernames {
		reviewers[i] = domain.ReviewerInfo{Username: u}
	}
	mr := domain.MergeRequest{
		ID: iid, IID: iid, ProjectID: 100, ProjectPath: editorTestRepo,
		Title: "feat(OD-1): related change", Reviewers: reviewers,
	}
	mr.SetManagedApprovers(approverUsernames)
	return mr
}

func newTestReviewerEditor(siblings []domain.MergeRequest, src *mocks.MockMergeRequestSource) *reviewerEditorWidget {
	return newReviewerEditorWidget(
		context.Background(), focusedMR(), siblings, Styles{}, DefaultReviewerEditorKeyMap, src, nil,
		domain.NewTicketKeyMatcher(false),
	)
}

// --- Confirm branching ---

func TestReviewerEditorWidget_NoSiblings_ConfirmSavesDirectly(t *testing.T) {
	src := mocks.NewMockMergeRequestSource(t)
	// An unedited confirm changes nothing, so the write use case only re-reads the MR.
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(10)).Return(focusedMR(), nil).Once()

	w := newTestReviewerEditor(nil, src) // no siblings
	updated, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	w2 := updated.(*reviewerEditorWidget)

	assert.True(t, w2.saving, "expected saving=true on the direct-save path")
	require.NotNil(t, cmd, "expected a non-nil save command")
	msg := cmd()
	_, ok := msg.(ReviewersSavedMsg)
	assert.True(t, ok, "expected ReviewersSavedMsg, got %T", msg)
}

func TestReviewerEditorWidget_SingleSelfSibling_ConfirmSavesDirectly(t *testing.T) {
	// SiblingMRs includes the focused MR itself; a length-1 slice means "no
	// other siblings" and must take the same direct-save path as nil.
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(10)).Return(focusedMR(), nil).Once()

	w := newTestReviewerEditor([]domain.MergeRequest{focusedMR()}, src)
	_, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_, ok := cmd().(ReviewersSavedMsg)
	assert.True(t, ok, "expected direct save when siblings only contains the focused MR")
}

func TestReviewerEditorWidget_WithSiblings_ConfirmOpensPreview(t *testing.T) {
	siblings := []domain.MergeRequest{focusedMR(), siblingMR(20, editorTestApprover), siblingMR(30, editorTestOther)}
	w := newTestReviewerEditor(siblings, nil) // src unused on this path

	updated, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	w2 := updated.(*reviewerEditorWidget)

	assert.False(t, w2.saving, "saving must stay false when handing off to the preview screen")
	require.NotNil(t, cmd, "expected a non-nil preview command")
	msg, ok := cmd().(BatchReviewerEditorPreviewMsg)
	require.True(t, ok, "expected BatchReviewerEditorPreviewMsg, got %T", cmd())
	assert.Len(t, msg.Siblings, 2, "expected 2 siblings forwarded, self excluded")
	assert.Equal(t, focusedMR().IID, msg.FocusedMR.IID)
	assert.Equal(t, msg.Staged, msg.Baseline, "an unedited staging buffer equals the baseline it started from")
}

func TestReviewerEditorWidget_Remove_KeepsBaselineIntact(t *testing.T) {
	siblings := []domain.MergeRequest{focusedMR(), siblingMR(20)}
	w := newTestReviewerEditor(siblings, nil)

	updated, _ := w.Update(tea.KeyPressMsg{Text: "d", Code: 'd'})
	w2 := updated.(*reviewerEditorWidget)
	_, cmd := w2.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msg, ok := cmd().(BatchReviewerEditorPreviewMsg)

	require.True(t, ok, "expected BatchReviewerEditorPreviewMsg, got %T", cmd())
	assert.Empty(t, msg.Staged, "the removed reviewer is gone from the staged list")
	require.Len(t, msg.Baseline, 1, "the baseline still records who was on the MR when the editor opened")
	assert.Equal(t, editorTestApprover, msg.Baseline[0].Username)
}

func TestReviewerEditorWidget_WithSiblings_ConfirmForwardsKnownIDs(t *testing.T) {
	// The editor's own resolved IDs must reach the batch write path so it can
	// reuse them instead of starting from an empty map per target — the
	// divergence the shared write use case (makeReviewerWriteCmd) closes.
	siblings := []domain.MergeRequest{focusedMR(), siblingMR(20, editorTestApprover)}
	w := newTestReviewerEditor(siblings, nil)
	w.SetMembers([]domain.ProjectMember{{UserID: 1, Username: editorTestApprover}}, nil)

	_, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msg, ok := cmd().(BatchReviewerEditorPreviewMsg)
	require.True(t, ok, "expected BatchReviewerEditorPreviewMsg, got %T", cmd())
	assert.Equal(t, map[string]int64{editorTestApprover: 1}, msg.KnownIDs)
}

// --- Sibling panel navigation ---

func TestReviewerEditorWidget_Tab_TogglesPanel(t *testing.T) {
	w := newTestReviewerEditor([]domain.MergeRequest{focusedMR(), siblingMR(20)}, nil)
	assert.Equal(t, reviewerEditorPanelReviewers, w.panel, "expected reviewers panel focused initially")

	updated, _ := w.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	w2 := updated.(*reviewerEditorWidget)
	assert.Equal(t, reviewerEditorPanelSiblings, w2.panel, "expected siblings panel after first tab")

	updated, _ = w2.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	w3 := updated.(*reviewerEditorWidget)
	assert.Equal(t, reviewerEditorPanelReviewers, w3.panel, "expected reviewers panel after second tab")
}

func TestReviewerEditorWidget_SiblingsPanel_DownMovesSiblingCursorOnly(t *testing.T) {
	w := newTestReviewerEditor([]domain.MergeRequest{focusedMR(), siblingMR(20), siblingMR(30)}, nil)
	w.panel = reviewerEditorPanelSiblings

	updated, _ := w.Update(tea.KeyPressMsg{Text: "j", Code: 'j'})
	w2 := updated.(*reviewerEditorWidget)

	assert.Equal(t, 1, w2.sibCursor, "expected sibCursor=1")
	assert.Equal(t, 0, w2.cursor, "expected reviewer cursor unchanged at 0")
}

func TestReviewerEditorWidget_SiblingsPanel_ToggleApproverIsNoop(t *testing.T) {
	w := newTestReviewerEditor([]domain.MergeRequest{focusedMR(), siblingMR(20)}, nil)
	w.panel = reviewerEditorPanelSiblings
	before := w.staged[0].IsApprover

	updated, _ := w.Update(tea.KeyPressMsg{Text: " ", Code: ' '})
	w2 := updated.(*reviewerEditorWidget)

	assert.Equal(t, before, w2.staged[0].IsApprover, "toggling approver from the siblings panel must be a no-op")
}

func TestReviewerEditorWidget_SiblingsPanel_SearchIsNoop(t *testing.T) {
	w := newTestReviewerEditor([]domain.MergeRequest{focusedMR(), siblingMR(20)}, nil)
	w.panel = reviewerEditorPanelSiblings

	updated, _ := w.Update(tea.KeyPressMsg{Text: "/", Code: '/'})
	w2 := updated.(*reviewerEditorWidget)

	assert.Equal(t, reviewerEditorModeList, w2.mode, "search must not activate from the siblings panel")
}

// --- Sibling additions rendering ---

func TestReviewerEditorWidget_RenderSiblings_OmitsSelfAndShowsOnlyAdditions(t *testing.T) {
	siblings := []domain.MergeRequest{
		focusedMR(),                       // self — excluded from the list entirely
		siblingMR(20, editorTestApprover), // already has everything staged — no diff
		siblingMR(30, editorTestOther),    // lacks the staged approver — inline addition
	}
	w := newTestReviewerEditor(siblings, nil)
	w.panel = reviewerEditorPanelSiblings

	out := w.render()

	assert.Len(t, w.siblings, 2, "expected self excluded, only the two other siblings kept")
	assert.NotContains(t, out, "(this)", "self must not appear in the sibling list at all")
	assert.Contains(t, out, "+@"+editorTestApprover, "expected the addition applying the edit would make, inline")
	assert.NotContains(t, out, "-@", "applying to a sibling never removes anyone, so no removal is previewed")
}

func TestReviewerEditorWidget_Render_HeightIsStableAcrossPanelsAndRemoval(t *testing.T) {
	siblings := []domain.MergeRequest{focusedMR(), siblingMR(20, editorTestOther), siblingMR(30)}
	w := newTestReviewerEditor(siblings, nil)
	want := layoutShape(w.render())

	w.panel = reviewerEditorPanelSiblings
	assert.Len(t, layoutShape(w.render()), len(want), "switching to the siblings panel must not resize the modal")

	w.panel = reviewerEditorPanelReviewers
	updated, _ := w.Update(tea.KeyPressMsg{Text: "d", Code: 'd'})
	w = updated.(*reviewerEditorWidget)
	assert.Len(t, layoutShape(w.render()), len(want), "removing a reviewer must not resize the modal")

	updated, _ = w.Update(tea.KeyPressMsg{Text: "/", Code: '/'})
	w = updated.(*reviewerEditorWidget)
	assert.Len(t, layoutShape(w.render()), len(want), "entering search must not resize the modal")
}

// layoutShape returns the display width of each line of s.
func layoutShape(s string) []int {
	lines := strings.Split(s, "\n")
	widths := make([]int, len(lines))
	for i, l := range lines {
		widths[i] = lip.Width(l)
	}
	return widths
}

func TestReviewerEditorWidget_RenderSiblings_DetailsPaneShowsFocusedTitle(t *testing.T) {
	siblings := []domain.MergeRequest{focusedMR(), siblingMR(20, editorTestOther)}
	w := newTestReviewerEditor(siblings, nil)
	w.panel = reviewerEditorPanelSiblings

	out := w.render()

	assert.Contains(t, out, siblings[1].Title, "expected the focused sibling's title in the details pane below the list")
}

func TestNewBatchPreviewWidget_PinsFocusedRowAndLeavesSiblingsOptIn(t *testing.T) {
	focused := focusedMR()
	siblings := []domain.MergeRequest{siblingMR(20, editorTestApprover), siblingMR(30, editorTestOther)}
	staged := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}

	w := newBatchPreviewWidget(staged, staged, siblings, focused, nil, Styles{}, DefaultBatchPreviewKeyMap)

	require.Len(t, w.rows, 3, "expected the focused MR plus its two siblings as rows")
	assert.True(t, w.rows[0].focused, "expected the focused MR pinned as rows[0]")
	assert.True(t, w.rows[0].included, "the focused MR is always written")
	assert.False(t, w.rows[0].hasChange, "staged matches focused's current reviewers, so no change")
	assert.False(t, w.rows[1].included, "siblings start unchecked: applying to them is opt-in")
	assert.False(t, w.rows[2].included, "siblings start unchecked: applying to them is opt-in")
	assert.False(t, w.rows[1].hasChange, "sibling already has the staged approver, so the union adds nothing")
	assert.True(t, w.rows[2].hasChange, "sibling lacks the staged approver, so the union adds it")
}

func TestBatchPreviewWidget_CollectTargets_IncludesFocusedOnlyWhenChanged(t *testing.T) {
	focused := focusedMR() // current reviewer/approver: editorTestApprover

	unchanged := newBatchPreviewWidget(
		[]stagedReviewer{{Username: editorTestApprover, IsApprover: true}}, nil,
		nil, focused, nil, Styles{}, DefaultBatchPreviewKeyMap,
	)
	assert.Empty(t, unchanged.collectTargets(), "no siblings and no change to focused MR means nothing to write")

	changed := newBatchPreviewWidget(
		[]stagedReviewer{{Username: editorTestOther, IsApprover: true}}, nil,
		nil, focused, nil, Styles{}, DefaultBatchPreviewKeyMap,
	)
	targets := changed.collectTargets()
	require.Len(t, targets, 1, "expected focused MR's own changed edit to be included even with no siblings")
	assert.Equal(t, focused.IID, targets[0].IID)
}

func TestBatchPreviewWidget_CollectTargets_SiblingsJoinOnlyWhenTicked(t *testing.T) {
	focused := focusedMR()
	sib := siblingMR(20, editorTestApprover)
	staged := []stagedReviewer{{Username: editorTestOther, IsApprover: true}}
	w := newBatchPreviewWidget(staged, nil, []domain.MergeRequest{sib}, focused, nil, Styles{}, DefaultBatchPreviewKeyMap)

	require.Len(t, w.collectTargets(), 1, "only the focused MR is written until a sibling is ticked")

	updated, _ := w.Update(tea.KeyPressMsg{Text: "j", Code: 'j'})
	updated, _ = updated.Update(tea.KeyPressMsg{Text: " ", Code: ' '})
	w2 := updated.(*batchPreviewWidget)

	assert.Len(t, w2.collectTargets(), 2, "the ticked sibling joins the focused MR as a write target")
}

func TestBatchPreviewWidget_ToggleAll_TicksEverySiblingThenNone(t *testing.T) {
	focused := focusedMR()
	siblings := []domain.MergeRequest{
		siblingMR(20, editorTestApprover), // already has the staged approver: no change
		siblingMR(30, editorTestOther),
		siblingMR(40, editorTestOther),
	}
	staged := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}
	w := newBatchPreviewWidget(staged, staged, siblings, focused, nil, Styles{}, DefaultBatchPreviewKeyMap)
	ctrlA := tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	sel := func(w *batchPreviewWidget) []bool {
		out := make([]bool, len(w.rows))
		for i, r := range w.rows {
			out[i] = r.included
		}
		return out
	}

	// Mixed: one sibling ticked by hand.
	w.rows[2].included = true
	updated, _ := w.Update(ctrlA)
	w = updated.(*batchPreviewWidget)
	assert.Equal(t, []bool{true, true, true, true}, sel(w), "a mixed selection ticks every sibling, no-change rows too")
	assert.Len(t, w.collectTargets(), 2, "a ticked no-change sibling still writes nothing")

	updated, _ = w.Update(ctrlA)
	w = updated.(*batchPreviewWidget)
	assert.Equal(t, []bool{true, false, false, false}, sel(w), "all ticked flips to none; the focused row stays")

	updated, _ = w.Update(ctrlA)
	w = updated.(*batchPreviewWidget)
	assert.Equal(t, []bool{true, true, true, true}, sel(w), "none ticked flips back to all")
}

func TestBatchPreviewWidget_Confirm_CarriesBaselineAndFocusedMR(t *testing.T) {
	focused := focusedMR()
	baseline := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}
	staged := []stagedReviewer{{Username: editorTestOther}}
	w := newBatchPreviewWidget(staged, baseline, nil, focused, nil, Styles{}, DefaultBatchPreviewKeyMap)

	_, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msg, ok := cmd().(BatchPreviewConfirmedMsg)

	require.True(t, ok, "expected BatchPreviewConfirmedMsg, got %T", cmd())
	assert.Equal(t, baseline, msg.Baseline)
	assert.Equal(t, focused.Key(), msg.FocusedMR.Key())
}

// previewWithSibling builds a preview over the focused MR (reviewer+approver alice) and
// one sibling (reviewer+approver carol), staging bob as a plain reviewer.
func previewWithSibling() *batchPreviewWidget {
	staged := []stagedReviewer{{Username: editorTestOther}}
	baseline := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}
	return newBatchPreviewWidget(
		staged, baseline, []domain.MergeRequest{siblingMR(20, "carol")}, focusedMR(), nil,
		Styles{}, DefaultBatchPreviewKeyMap,
	)
}

func TestBatchPreviewWidget_Render_ShowsTitlesAndEachRowsOwnDiff(t *testing.T) {
	w := previewWithSibling()
	sib := siblingMR(20, "carol")

	out := w.render()

	assert.Contains(t, out, focusedMR().Title, "expected the focused MR's own title shown, not just its siblings'")
	assert.Contains(t, out, "(this)", "expected the focused row marked as non-selectable")
	assert.Contains(t, out, sib.Title, "expected the sibling's MR title shown in the preview row")
	assert.Contains(t, out, "-@"+editorTestApprover+" +@"+editorTestOther,
		"expected the focused row's diff (alice dropped, bob added) inline, no space after the sign")
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, sib.Title) {
			assert.Contains(t, line, "+@"+editorTestOther,
				"expected the sibling's addition of bob on its own row, even though it is not ticked")
		}
	}
	assert.NotContains(t, out, "-@carol", "applying to a sibling never removes its own reviewers")
}

func TestBatchPreviewWidget_Toggle_FocusedRowIsNotSelectable(t *testing.T) {
	w := previewWithSibling()

	updated, _ := w.Update(tea.KeyPressMsg{Text: " ", Code: ' '})
	w2 := updated.(*batchPreviewWidget)

	assert.True(t, w2.rows[0].included, "expected the focused row to stay included — it is not selectable")
}

func TestBatchPreviewWidget_Layout_IsStableWhenTogglingAndMoving(t *testing.T) {
	w := previewWithSibling()
	want := layoutShape(w.render())

	// Move onto the sibling row, tick it, untick it: nothing may resize or shift.
	steps := []struct {
		name string
		key  tea.KeyPressMsg
	}{
		{"move to sibling", tea.KeyPressMsg{Text: "j", Code: 'j'}},
		{"tick sibling", tea.KeyPressMsg{Text: " ", Code: ' '}},
		{"untick sibling", tea.KeyPressMsg{Text: " ", Code: ' '}},
		{"move back to focused", tea.KeyPressMsg{Text: "k", Code: 'k'}},
	}
	var model tea.Model = w
	for _, step := range steps {
		model, _ = model.Update(step.key)
		got := layoutShape(model.(*batchPreviewWidget).render())
		assert.Equal(t, want, got, "layout (line count and widths) must not change on %q", step.name)
	}
}

func TestBatchPreviewWidget_Render_DetailsPaneShowsQualifiedDiffForCursorRow(t *testing.T) {
	w := previewWithSibling()

	out := w.render()
	assert.Contains(t, out, "+@"+editorTestOther+" (reviewer)",
		"expected the cursor-focused row's qualified diff in the details pane")
	assert.Contains(t, out, "-@"+editorTestApprover+" (approver)",
		"expected the cursor-focused row's qualified diff in the details pane")

	// Move down to the sibling row: the details pane should now describe it instead.
	updated, _ := w.Update(tea.KeyPressMsg{Text: "j", Code: 'j'})
	out2 := updated.(*batchPreviewWidget).render()
	assert.Contains(t, out2, "+@"+editorTestOther+" (reviewer)", "expected the sibling row's qualified diff once focused")
	assert.NotContains(t, out2, "(approver)", "applying to a sibling never removes an approver")
}

// --- reviewerWriteDiff dedup ---

func TestReviewerWriteDiff_ApproverAdditionDropsRedundantReviewerEntry(t *testing.T) {
	mr := siblingMR(20) // no reviewers yet
	staged := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}

	reviewersAdded, reviewersRemoved, approversAdded, approversRemoved := reviewerWriteDiff(staged, nil, mr, false)

	assert.Empty(t, reviewersAdded, "a brand new approver must not also show as a plain reviewer addition")
	assert.Empty(t, reviewersRemoved)
	assert.Equal(t, []string{editorTestApprover}, approversAdded)
	assert.Empty(t, approversRemoved)
}

func TestReviewerWriteDiff_ApproverRemovalDropsRedundantReviewerEntry(t *testing.T) {
	mr := siblingMR(20, editorTestApprover) // currently a reviewer and approver
	baseline := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}}
	var staged []stagedReviewer // removed entirely

	reviewersAdded, reviewersRemoved, approversAdded, approversRemoved := reviewerWriteDiff(staged, baseline, mr, false)

	assert.Empty(t, reviewersAdded)
	assert.Empty(t, approversAdded)
	assert.Equal(t, []string{editorTestApprover}, approversRemoved)
	assert.Empty(t, reviewersRemoved, "a removed approver must not also show as a plain reviewer removal")
}

// authoredMR is focusedMR with its author, editorTestAuthor, also a reviewer
// and a member of the managed approval rule; the reviewer editor never lists
// the author.
func authoredMR() domain.MergeRequest {
	mr := focusedMR()
	mr.Author = editorTestAuthor
	mr.Reviewers = append(mr.Reviewers, domain.ReviewerInfo{Username: editorTestAuthor})
	mr.SetManagedApprovers([]string{editorTestApprover, editorTestAuthor})
	return mr
}

// previewFromEditor confirms the editor opened on focused, with siblings, and
// builds the batch preview its confirm hands off to.
func previewFromEditor(t *testing.T, w *reviewerEditorWidget) *batchPreviewWidget {
	t.Helper()
	_, cmd := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	msg, ok := cmd().(BatchReviewerEditorPreviewMsg)
	require.True(t, ok, "expected BatchReviewerEditorPreviewMsg")
	return newBatchPreviewWidget(
		msg.Staged, msg.Baseline, msg.Siblings, msg.FocusedMR, msg.KnownIDs, Styles{}, DefaultBatchPreviewKeyMap)
}

func TestBatchPreview_UneditedSaveLeavesTheAuthorAlone(t *testing.T) {
	focused := authoredMR()
	w := newReviewerEditorWidget(
		context.Background(), focused, []domain.MergeRequest{focused, siblingMR(20, editorTestApprover)},
		Styles{}, DefaultReviewerEditorKeyMap, nil, nil, domain.NewTicketKeyMatcher(false),
	)

	p := previewFromEditor(t, w)

	require.NotEmpty(t, p.rows)
	assert.False(t, p.rows[0].hasChange, "an unedited save changes nothing on the MR")
	assert.Empty(t, p.collectTargets(), "an unedited save writes nothing")
	assert.NotContains(t, p.render(), "-@"+editorTestAuthor, "the author is never shown as removed")
}

func TestBatchPreview_EditLeavesTheAuthorAlone(t *testing.T) {
	focused := authoredMR()
	w := newReviewerEditorWidget(
		context.Background(), focused, []domain.MergeRequest{focused, siblingMR(20)},
		Styles{}, DefaultReviewerEditorKeyMap, nil, nil, domain.NewTicketKeyMatcher(false),
	)
	w.staged = append(w.staged, stagedReviewer{Username: editorTestOther, UserID: 2})

	p := previewFromEditor(t, w)

	require.NotEmpty(t, p.rows)
	row := p.renderRow(0)
	assert.Contains(t, row, "+@"+editorTestOther, "the reviewer the user added is a change")
	assert.NotContains(t, row, "-@", "nothing is removed: the author stays a reviewer and an approver")
}

func TestReviewerWriteDiff_UnionReportsOnlyAdditions(t *testing.T) {
	mr := siblingMR(20, editorTestApprover) // currently a reviewer and approver
	staged := []stagedReviewer{{Username: editorTestOther, IsApprover: true}}

	reviewersAdded, reviewersRemoved, approversAdded, approversRemoved := reviewerWriteDiff(staged, nil, mr, true)

	assert.Empty(t, reviewersAdded, "a new approver is reported as an approver addition only")
	assert.Equal(t, []string{editorTestOther}, approversAdded)
	assert.Empty(t, reviewersRemoved, "a union never removes a reviewer")
	assert.Empty(t, approversRemoved, "a union never clears an approver flag")
}

func TestReviewerWriteDiff_UnionNeverClearsApproverFlag(t *testing.T) {
	mr := siblingMR(20, editorTestApprover)
	staged := []stagedReviewer{{Username: editorTestApprover}} // staged as a plain reviewer

	reviewersAdded, reviewersRemoved, approversAdded, approversRemoved := reviewerWriteDiff(staged, nil, mr, true)

	assert.Empty(t, reviewersAdded)
	assert.Empty(t, reviewersRemoved)
	assert.Empty(t, approversAdded)
	assert.Empty(t, approversRemoved)
}

// --- Shared reviewer-write use case (mrr-arch-improve-2026-08-j83.3) ---

func TestMakeReviewerWriteCmd_ReusesSeededKnownIDs(t *testing.T) {
	// A staged reviewer with an unresolved UserID must still avoid a
	// GetProjectMembers call when the caller already seeded knownIDs for that
	// username — this is the fix for the divergence where the batch-write path
	// used to always start knownIDs empty, unlike the single-edit save path.
	target := siblingMR(20) // no reviewers yet
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(20)).Return(target, nil).Twice() // live read + refetch
	src.EXPECT().SetReviewers(mock.Anything, int64(100), int64(20), []int64{1}).Return(nil).Once()
	src.EXPECT().SaveApprovers(mock.Anything, int64(100), int64(20), []int64{1}).Return(nil).Once()

	staged := []stagedReviewer{{Username: editorTestApprover, IsApprover: true}} // UserID unresolved
	knownIDs := map[string]int64{editorTestApprover: 1}

	cmd := makeReviewerWriteCmd(context.Background(), src, target, staged, nil, mrsvc.ReviewerWriteUnion, knownIDs)
	result := cmd()
	msg, ok := result.(ReviewersSavedMsg)
	require.True(t, ok, "expected ReviewersSavedMsg, got %T", result)
	require.NoError(t, msg.Err)
	// No GetProjectMembers expectation was registered above; an unexpected
	// call on a mockery mock panics immediately, so the absence of a panic
	// here is what proves it wasn't called.
}

func TestMakeReviewerWriteCmd_UnionKeepsTargetsOwnReviewersAndApprovers(t *testing.T) {
	// A non-focused target keeps the reviewers and approvers it already has: the
	// staged edit is unioned into what GitLab reports for that MR, not written
	// over it.
	target := siblingMR(20, editorTestApprover) // approver: editorTestApprover
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(20)).Return(target, nil).Twice() // live read + refetch
	src.EXPECT().SetReviewers(mock.Anything, int64(100), int64(20), []int64{1, 2}).Return(nil).Once()
	src.EXPECT().SaveApprovers(mock.Anything, int64(100), int64(20), []int64{1, 2}).Return(nil).Once()

	// The staged approver is not on the target yet; the target's own approver is not staged.
	staged := []stagedReviewer{{Username: editorTestOther, IsApprover: true, UserID: 2}}
	knownIDs := map[string]int64{editorTestApprover: 1}

	cmd := makeReviewerWriteCmd(context.Background(), src, target, staged, nil, mrsvc.ReviewerWriteUnion, knownIDs)
	result := cmd()
	msg, ok := result.(ReviewersSavedMsg)
	require.True(t, ok, "expected ReviewersSavedMsg, got %T", result)
	require.NoError(t, msg.Err)
	assert.True(t, msg.ApproversChanged, "expected the new approver to count as an approver change")
}

// --- Approvers from rules mrboard does not manage ---

// testUserDave is a username shared by tests that need a fourth person.
const testUserDave = "dave"

const (
	editorTestLocked     = testUserDave
	editorTestLockedOnly = "erin"
	editorTestRepoRule   = "orekit-stelar"
)

// lockedFocusedMR is focusedMR plus a repository rule that makes one reviewer
// (dave) and one non-reviewer (erin) approvers.
func lockedFocusedMR() domain.MergeRequest {
	mr := focusedMR()
	mr.Reviewers = append(mr.Reviewers, domain.ReviewerInfo{Username: editorTestLocked})
	mr.ApproverRules = append(mr.ApproverRules, domain.ApproverRule{
		Name: editorTestRepoRule, Approvers: []string{editorTestLocked, editorTestLockedOnly}, ApprovalsRequired: 2,
	})
	mr.SetManagedApprovers(mr.ManagedApprovers())
	return mr
}

func newLockedTestReviewerEditor() *reviewerEditorWidget {
	return newReviewerEditorWidget(
		context.Background(), lockedFocusedMR(), nil, Styles{}, DefaultReviewerEditorKeyMap, nil, nil,
		domain.NewTicketKeyMatcher(false),
	)
}

func TestReviewerEditorWidget_LockedRow_ToggleIsNoop(t *testing.T) {
	w := newLockedTestReviewerEditor()
	require.Len(t, w.staged, 2)
	require.Equal(t, editorTestLocked, w.staged[1].Username)
	require.True(t, w.staged[1].IsApprover, "a locked reviewer starts ticked")
	w.cursor = 1

	updated, _ := w.Update(tea.KeyPressMsg{Text: " ", Code: ' '})
	w2 := updated.(*reviewerEditorWidget)

	assert.True(t, w2.staged[1].IsApprover, "space must not untick a locked approver")
	assert.Equal(t, []string{editorTestRepoRule}, w2.staged[1].LockedBy)
}

func TestReviewerEditorWidget_OptionalRuleMemberIsNotLocked(t *testing.T) {
	mr := lockedFocusedMR()
	mr.ApproverRules[len(mr.ApproverRules)-1].ApprovalsRequired = 1
	mr.SetManagedApprovers(mr.ManagedApprovers())
	w := newReviewerEditorWidget(
		context.Background(), mr, nil, Styles{}, DefaultReviewerEditorKeyMap, nil, nil,
		domain.NewTicketKeyMatcher(false),
	)
	require.Len(t, w.staged, 2)
	require.Equal(t, editorTestLocked, w.staged[1].Username)
	assert.Empty(t, w.staged[1].LockedBy, "a rule needing one of two approvals locks no one")
	assert.False(t, w.staged[1].IsApprover, "a member of an optional rule starts unticked")
	assert.NotContains(t, w.render(), "🔒", "no row is locked")

	w.cursor = 1
	updated, _ := w.Update(tea.KeyPressMsg{Text: " ", Code: ' '})
	assert.True(t, updated.(*reviewerEditorWidget).staged[1].IsApprover, "space ticks an optional rule's member")
}

func TestReviewerEditorWidget_LockedRow_RendersRuleNameAndSummary(t *testing.T) {
	out := newLockedTestReviewerEditor().render()

	var lockedRow string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, editorTestLocked) {
			lockedRow = line
		}
	}
	require.NotEmpty(t, lockedRow, "the locked reviewer must be listed")
	assert.Contains(t, lockedRow, markerFixed, "a locked row shows the fixed marker")
	assert.Contains(t, lockedRow, "🔒 "+editorTestRepoRule, "a locked row names its rule")
	assert.Contains(t, out, "also approvers: "+editorTestRepoRule+": "+editorTestLockedOnly,
		"approvers a rule adds who are not reviewers are summarized by rule")
}

func TestReviewerWriteDiff_UnionLockedApproverIsPlainReviewer(t *testing.T) {
	mr := siblingMR(20) // no reviewers
	staged := []stagedReviewer{{Username: editorTestLocked, IsApprover: true, LockedBy: []string{editorTestRepoRule}}}

	reviewersAdded, _, approversAdded, _ := reviewerWriteDiff(staged, nil, mr, true)

	assert.Equal(t, []string{editorTestLocked}, reviewersAdded)
	assert.Empty(t, approversAdded, "a rule's approver on the edited MR is not the user's pick elsewhere")
}

func TestMakeReviewerWriteCmd_UnionNeverCopiesLockedApprover(t *testing.T) {
	// The locked approver joins the sibling as a reviewer only: nothing is
	// written to the sibling's managed approval rule.
	target := siblingMR(20) // no reviewers, no managed members
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(20)).Return(target, nil).Twice() // live read + refetch
	src.EXPECT().SetReviewers(mock.Anything, int64(100), int64(20), []int64{4}).Return(nil).Once()

	staged := []stagedReviewer{
		{Username: editorTestLocked, IsApprover: true, UserID: 4, LockedBy: []string{editorTestRepoRule}},
	}

	cmd := makeReviewerWriteCmd(context.Background(), src, target, staged, nil, mrsvc.ReviewerWriteUnion, nil)
	result := cmd()
	msg, ok := result.(ReviewersSavedMsg)
	require.True(t, ok, "expected ReviewersSavedMsg, got %T", result)
	require.NoError(t, msg.Err)
	assert.False(t, msg.ApproversChanged, "no SaveApprovers call for a locked approver")
}

func TestMakeReviewerWriteCmd_OldSnapshotWithoutRulesWritesOnlyTheManagedDelta(t *testing.T) {
	// A board loaded from a snapshot written before rules were recorded has no
	// ApproverRules: dave looks like a plain ticked approver. The write re-reads
	// the MR, sees the repository rule, and puts only the new pick in the
	// managed rule.
	snapshot := domain.MergeRequest{
		ID: 1, IID: 10, ProjectID: 100, ProjectPath: editorTestRepo, Title: "feat(OD-1): change",
		Reviewers: []domain.ReviewerInfo{{Username: editorTestLocked, IsApprover: true}},
		Approvers: []string{editorTestLocked},
	}
	live := snapshot
	live.ApproverRules = []domain.ApproverRule{
		{Name: editorTestRepoRule, Approvers: []string{editorTestLocked}, ApprovalsRequired: 1},
	}
	live.SetManagedApprovers(nil)

	w := newReviewerEditorWidget(
		context.Background(), snapshot, nil, Styles{}, DefaultReviewerEditorKeyMap, nil, nil,
		domain.NewTicketKeyMatcher(false),
	)
	require.Len(t, w.staged, 1)
	assert.Empty(t, w.staged[0].LockedBy, "an old snapshot cannot tell which rule dave comes from")

	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchMR(mock.Anything, int64(100), int64(10)).Return(live, nil).Twice()
	src.EXPECT().SetReviewers(mock.Anything, int64(100), int64(10), []int64{4, 2}).Return(nil).Once()
	src.EXPECT().SaveApprovers(mock.Anything, int64(100), int64(10), []int64{2}).Return(nil).Once()

	staged := append(append([]stagedReviewer(nil), w.staged...),
		stagedReviewer{Username: editorTestOther, IsApprover: true, UserID: 2})
	staged[0].UserID = 4
	cmd := makeReviewerWriteCmd(context.Background(), src, snapshot, staged, w.baseline, mrsvc.ReviewerWriteEdit, nil)
	msg, ok := cmd().(ReviewersSavedMsg)
	require.True(t, ok)
	require.NoError(t, msg.Err)
	assert.Equal(t, []string{editorTestOther}, msg.MR.ManagedApprovers(), "dave stays out of the managed rule")
	assert.Equal(t, []string{editorTestOther, editorTestLocked}, msg.MR.Approvers)
}

func TestReviewerEditorWidget_OtherApproversLine_FitsTheModalWidth(t *testing.T) {
	mr := lockedFocusedMR()
	many := make([]string, 0, 30)
	for i := range 30 {
		many = append(many, "approver-with-a-long-username-"+string(rune('a'+i%26)))
	}
	mr.ApproverRules = append(mr.ApproverRules, domain.ApproverRule{
		Name: "a-very-long-project-rule", Approvers: many, ApprovalsRequired: len(many),
	})
	mr.SetManagedApprovers(mr.ManagedApprovers())
	w := newReviewerEditorWidget(
		context.Background(), mr, nil, Styles{}, DefaultReviewerEditorKeyMap, nil, nil,
		domain.NewTicketKeyMatcher(false),
	)

	line := w.otherApproversLine()
	require.NotEmpty(t, line)
	assert.LessOrEqual(t, lip.Width(line), max(lip.Width(reviewerListHint), lip.Width(reviewerSibHint)),
		"the summary line is truncated to the modal's content width")
}

func TestReviewerEditorWidget_ManagedMemberGitLabDoesNotLetApprove_StartsTicked(t *testing.T) {
	mr := domain.MergeRequest{
		IID: 10, ProjectID: 100, ProjectPath: editorTestRepo,
		Reviewers: []domain.ReviewerInfo{{Username: editorTestApprover}, {Username: editorTestOther}},
	}
	mr.ApplyApproverRules([]domain.ApproverRule{{
		Name: domain.ManagedApproverRuleName, Approvers: []string{editorTestApprover},
		Members: []string{editorTestApprover, editorTestOther}, ApprovalsRequired: 2, Managed: true,
	}})
	require.False(t, mr.Reviewers[1].IsApprover, "GitLab leaves the other member out of the eligible approvers")

	w := newReviewerEditorWidget(context.Background(), mr, nil, Styles{}, DefaultReviewerEditorKeyMap,
		mocks.NewMockMergeRequestSource(t), nil, domain.NewTicketKeyMatcher(false))

	require.Len(t, w.staged, 2)
	assert.True(t, w.staged[0].IsApprover)
	assert.True(t, w.staged[1].IsApprover, "a managed member stays ticked, so a save keeps them on the rule")
}
