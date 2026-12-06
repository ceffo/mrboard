package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

// noopStore is a StateStore that always returns DefaultAppState and discards saves.
type noopStore struct{}

func (noopStore) Load() (domain.AppState, error) { return domain.DefaultAppState(), nil }
func (noopStore) Save(domain.AppState) error     { return nil }

// noopSnapshotStore is a SnapshotStore that always reports a cold cache and discards saves.
type noopSnapshotStore struct{}

func (noopSnapshotStore) Load() ([]domain.MergeRequest, time.Time, error) {
	return nil, time.Time{}, nil
}
func (noopSnapshotStore) Save([]domain.MergeRequest) error { return nil }

// makeModel creates a Model wired to a mock source and transitions it to
// stateBoard by delivering initialMRs via FetchResultMsg.
func makeModel(t *testing.T, initialMRs []domain.MergeRequest, currentUser string) Model {
	t.Helper()
	src := mocks.NewMockMergeRequestSource(t)
	// fetchCmd will call FetchAll once on Init; allow but don't require it.
	src.EXPECT().FetchAll(mock.Anything, mock.Anything).Return(initialMRs, nil).Maybe()

	cfg := &config.Config{CurrentUser: currentUser}
	m := New(context.Background(), cfg, src, noopStore{}, noopSnapshotStore{}, nil, nil, nil, nil, "dev", Options{})

	// Deliver results directly without running the real fetch.
	next, _ := m.Update(FetchResultMsg{MRs: initialMRs})
	return next.(Model)
}

func someMRs() []domain.MergeRequest {
	return []domain.MergeRequest{
		{
			ID: 1, IID: 10, Author: editorTestApprover, ProjectPath: "org/alpha",
			Reviewers: []domain.ReviewerInfo{{Username: editorTestOther, State: domain.ReviewerNotStarted}},
		},
		{
			ID: 2, IID: 20, Author: editorTestOther, ProjectPath: "org/beta",
			Reviewers: []domain.ReviewerInfo{{Username: editorTestApprover, State: domain.ReviewerNotStarted}},
		},
	}
}

// --- Fetch success ---

func TestModel_FetchResultMsg_TransitionsToBoardState(t *testing.T) {
	m := makeModel(t, someMRs(), "")
	assert.Equal(t, StateBoard, m.State())
}

func TestModel_FetchResultMsg_PopulatesAllMRs(t *testing.T) {
	mrs := someMRs()
	m := makeModel(t, mrs, "")
	assert.Len(t, m.AllMRs(), len(mrs))
}

// --- Fetch error ---

func TestModel_FetchErrMsg_TransitionsToErrorState(t *testing.T) {
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchAll(mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	m := New(context.Background(), &config.Config{}, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})
	next, _ := m.Update(FetchErrMsg{Err: errors.New("network down")})
	m2 := next.(Model)

	assert.Equal(t, StateError, m2.State())
	assert.NotEmpty(t, m2.ErrMsg(), "expected non-empty error message")
}

// --- Self-update success (docs/adr/0010-self-update-check.md) ---

// TestModel_SelfUpdateSucceededMsg_QuitsWithExitMessage covers the app
// closing itself after a successful self-update: the root model, not the
// version widget, owns quitting (a screen-wide action), and stashes the
// message execBoard prints once the terminal is restored.
func TestModel_SelfUpdateSucceededMsg_QuitsWithExitMessage(t *testing.T) {
	m := makeModel(t, someMRs(), "")
	assert.Empty(t, m.ExitMessage(), "want no exit message before a successful self-update")

	next, cmd := m.Update(selfUpdateSucceededMsg{message: "mrboard updated — restart mrboard to use the new version"})
	m2 := next.(Model)

	assert.Equal(t, "mrboard updated — restart mrboard to use the new version", m2.ExitMessage())
	require.NotNil(t, cmd)
	assert.Equal(t, tea.QuitMsg{}, cmd())
}

// --- Partial results ---

func TestModel_FetchResultMsg_PartialResults_ShowsMRsAndErrors(t *testing.T) {
	src := mocks.NewMockMergeRequestSource(t)
	src.EXPECT().FetchAll(mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	m := New(context.Background(), &config.Config{}, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})
	next, _ := m.Update(FetchResultMsg{
		MRs:    someMRs(),
		Errors: []error{errors.New("source A failed")},
	})
	m2 := next.(Model)

	assert.Equal(t, StateBoard, m2.State())
	assert.Len(t, m2.AllMRs(), 2)
	assert.Len(t, m2.Errors(), 1)
}

// --- Sort cycling ---

func TestModel_SortKey_CyclesField(t *testing.T) {
	m := makeModel(t, someMRs(), "")

	// Starting state: repo_iid asc. First 's' → repo_iid desc.
	m2, _ := m.Update(tea.KeyPressMsg{Text: "s", Code: 's'})
	m2m := m2.(Model)
	assert.Equal(t, "repo_iid", m2m.SortFieldKey(), "after 1st s: want repo_iid desc")
	assert.True(t, m2m.SortDesc(), "after 1st s: want repo_iid desc")

	// Second 's' → assignee asc.
	m3, _ := m2m.Update(tea.KeyPressMsg{Text: "s", Code: 's'})
	m3m := m3.(Model)
	assert.Equal(t, sortKeyAssignee, m3m.SortFieldKey(), "after 2nd s: want assignee asc")
	assert.False(t, m3m.SortDesc(), "after 2nd s: want assignee asc")

	// Third 's' → assignee desc.
	m4, _ := m3m.Update(tea.KeyPressMsg{Text: "s", Code: 's'})
	m4m := m4.(Model)
	assert.Equal(t, sortKeyAssignee, m4m.SortFieldKey(), "after 3rd s: want assignee desc")
	assert.True(t, m4m.SortDesc(), "after 3rd s: want assignee desc")

	// Fourth 's' → age asc.
	m5, _ := m4m.Update(tea.KeyPressMsg{Text: "s", Code: 's'})
	m5m := m5.(Model)
	assert.Equal(t, "age", m5m.SortFieldKey(), "after 4th s: want age asc")
	assert.False(t, m5m.SortDesc(), "after 4th s: want age asc")
}

// --- My-view toggle ---

func TestModel_TabKey_TogglesMyView(t *testing.T) {
	m := makeModel(t, someMRs(), "alice")
	assert.False(t, m.MyView(), "expected myView=false initially")

	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m2m := m2.(Model)
	assert.True(t, m2m.MyView(), "expected myView=true after first tab")

	m3, _ := m2m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m3m := m3.(Model)
	assert.False(t, m3m.MyView(), "expected myView=false after second tab")
}

func TestModel_TabKey_DisabledWithoutCurrentUser(t *testing.T) {
	m := makeModel(t, someMRs(), "") // no current user
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m2m := m2.(Model)
	assert.False(t, m2m.MyView(), "my-view should not activate when CurrentUser is empty")
}

// --- Detail panel open / close ---

func TestModel_EnterKey_OpensDetailPanel(t *testing.T) {
	// Need at least one MR in the board so FocusedMR() is non-nil.
	m := makeModel(t, someMRs(), "")

	// Deliver a detail result so we don't spin waiting for fetch.
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m2m := m2.(Model)
	// showDetail is set immediately on enter even before detail fetch resolves.
	assert.True(t, m2m.ShowDetail(), "expected showDetail=true after pressing enter")
}

func TestModel_EscKey_ClosesDetailPanel(t *testing.T) {
	m := makeModel(t, someMRs(), "")
	// Open detail first.
	m2, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m2m := m2.(Model)
	if !m2m.ShowDetail() {
		t.Skip("detail did not open — no focused MR, skipping close test")
	}

	// Close with esc.
	m3, _ := m2m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m3m := m3.(Model)
	assert.False(t, m3m.ShowDetail(), "expected showDetail=false after pressing esc")
}

// --- requireFocusedMR guard (mrr-arch-improve-2026-08-j83.2) ---

func TestRequireFocusedMR_CallsFnWhenFocused(t *testing.T) {
	m := makeModel(t, someMRs(), "")
	require.NotNil(t, m.board.FocusedMR())

	var got *domain.MergeRequest
	_, _ = m.requireFocusedMR("test-action", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
		got = mr
		return m, nil
	})
	assert.Equal(t, m.board.FocusedMR(), got, "expected fn to receive the focused MR")
}

func TestRequireFocusedMR_NoopWhenNotFocused(t *testing.T) {
	m := makeModel(t, nil, "")
	require.Nil(t, m.board.FocusedMR(), "expected an empty board to have no focused MR")

	called := false
	result, cmd := m.requireFocusedMR("test-action", func(_ *domain.MergeRequest) (tea.Model, tea.Cmd) {
		called = true
		return m, nil
	})
	assert.False(t, called, "fn must not run when no MR is focused")
	assert.Nil(t, cmd)
	assert.Equal(t, m, result.(Model))
}

// TestHandleKeyBoard_NotifyAndOpenTicket_NoFocusedMR covers the two guarded
// cases with extra conditions beyond "is an MR focused" (Notify also checks
// m.notifier, OpenTicket also checks the extracted ticket URL) — both must
// still no-op safely on an empty board after routing through requireFocusedMR.
func TestHandleKeyBoard_NotifyAndOpenTicket_NoFocusedMR(t *testing.T) {
	m := makeModel(t, nil, "")
	require.Nil(t, m.board.FocusedMR())

	for _, key := range []string{"n", "O"} {
		result, cmd := m.handleKeyBoard(tea.KeyPressMsg{Text: key, Code: rune(key[0])})
		assert.Nil(t, cmd, "key %q: expected no Cmd with no MR focused", key)
		assert.Equal(t, m, result.(Model), "key %q: expected an unchanged Model", key)
	}
}

// --- ticket index ---

const (
	ticketKeyAlpha = "OD-100"
	ticketKeyBeta  = "OD-200"
)

func mrWithTicketKey(id, iid int, ticketKey string) domain.MergeRequest {
	title := "no ticket key"
	if ticketKey != "" {
		title = "feat(" + ticketKey + "): change"
	}
	return domain.MergeRequest{ID: id, IID: iid, Title: title}
}

func TestModel_TicketIndex_BuildsOnFetch(t *testing.T) {
	mrs := []domain.MergeRequest{
		mrWithTicketKey(1, 10, ticketKeyAlpha),
		mrWithTicketKey(2, 20, ticketKeyAlpha), // sibling
		mrWithTicketKey(3, 30, ticketKeyBeta),
		{ID: 4, IID: 40, Title: "no ticket key"},
	}
	m := makeModel(t, mrs, "")

	got := m.SiblingMRs(ticketKeyAlpha)
	assert.Len(t, got, 2, "expected 2 siblings for %s", ticketKeyAlpha)
	assert.Len(t, m.SiblingMRs(ticketKeyBeta), 1, "expected 1 MR for %s", ticketKeyBeta)
}

func TestModel_TicketIndex_EmptyKeyReturnsNil(t *testing.T) {
	m := makeModel(t, someMRs(), "")
	assert.Nil(t, m.SiblingMRs(""), "expected nil for empty ticket key")
}

func TestModel_TicketIndex_NoTicketKeysProducesEmptyIndex(t *testing.T) {
	m := makeModel(t, someMRs(), "") // someMRs have no ticket keys in titles
	assert.Nil(t, m.SiblingMRs(ticketKeyAlpha), "expected nil when no MR has ticket key %s", ticketKeyAlpha)
}

// --- Selection identity (docs/adr/0005) ---
//
// board.SetMRs resolves focus from m.selected on every call, so every
// applyMRFilter() call site keeps the same MR selected by construction. These
// tests exercise four of those call sites directly through Model.Update.

// selectSecondMR moves focus down once, landing on someMRs()'s second card
// (IID 20), and returns the resulting Model.
func selectSecondMR(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Text: "j", Code: 'j'})
	return next.(Model)
}

func TestModel_Sort_KeepsSameMRSelected(t *testing.T) {
	m := selectSecondMR(t, makeModel(t, someMRs(), ""))
	want := m.Selected()
	require.Equal(t, 20, want.IID, "expected focus on the second MR before sorting")

	next, _ := m.Update(tea.KeyPressMsg{Text: "s", Code: 's'})
	m2 := next.(Model)

	assert.Equal(t, want, m2.Selected(), "sorting must not disturb the selected MR")
	require.NotNil(t, m2.board.FocusedMR())
	assert.Equal(t, want.IID, m2.board.FocusedMR().IID)
}

func TestModel_SprintToggle_KeepsSameMRSelected(t *testing.T) {
	m := selectSecondMR(t, makeModel(t, someMRs(), ""))
	want := m.Selected()
	require.Equal(t, 20, want.IID)

	next, _ := m.Update(tea.KeyPressMsg{Text: "S", Code: 's'})
	m2 := next.(Model)

	assert.Equal(t, want, m2.Selected(), "toggling the sprint filter must not disturb the selected MR")
	require.NotNil(t, m2.board.FocusedMR())
	assert.Equal(t, want.IID, m2.board.FocusedMR().IID)
}

func TestModel_SelectedMRFiltersToggleIndependently(t *testing.T) {
	mrs := []domain.MergeRequest{
		{IID: 1, Title: "feat(OD-1): Selected", Author: editorTestOther, Assignee: editorTestApprover},
		{IID: 2, Title: "feat(OD-1): Same ticket", Author: editorTestOther, Assignee: editorTestApprover},
		{IID: 3, Title: "feat(OD-10): Same author", Author: editorTestApprover},
		{IID: 4, Title: "Ticketless", Author: editorTestOther},
	}
	m := makeModel(t, mrs, "")
	require.Equal(t, mrs[0].Key(), m.Selected())

	for _, step := range []struct {
		key   rune
		shown int
		state string
	}{
		{'I', 2, "2/4 mrs · OD-1 (I)"},
		{'A', 2, "2/4 mrs · OD-1 (I) · author @" + editorTestApprover + " (A)"},
		{'I', 3, "3/4 mrs · author @" + editorTestApprover + " (A)"},
		{'A', 4, "4 mrs"},
	} {
		next, _ := m.Update(tea.KeyPressMsg{Code: step.key, Text: string(step.key)})
		m = next.(Model)
		assert.Equal(t, step.shown, m.header.shown)
		assert.Contains(t, plain(m.header.render()), step.state)
		assert.Equal(t, mrs[0].Key(), m.Selected())
	}
}

func TestModel_SelectedMRFilterCanClearAfterTheMatchingMRDisappears(t *testing.T) {
	mrs := someMRs()
	m := makeModel(t, mrs, "")
	key := tea.KeyPressMsg{Code: 'A', Text: "A"}
	next, _ := m.Update(key)
	m = next.(Model)
	next, _ = m.Update(FetchResultMsg{MRs: mrs[1:]})
	m = next.(Model)
	require.Nil(t, m.board.FocusedMR())

	next, _ = m.Update(key)
	m = next.(Model)
	assert.Empty(t, m.header.filter.Author)
	assert.Equal(t, 1, m.header.shown)
}

func TestModel_ViewToggle_KeepsSameMRSelected(t *testing.T) {
	m := selectSecondMR(t, makeModel(t, someMRs(), "bob"))
	want := m.Selected()
	require.Equal(t, 20, want.IID)

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m2 := next.(Model)

	assert.Equal(t, want, m2.Selected(), "toggling the view must not disturb the selected MR")
	require.NotNil(t, m2.board.FocusedMR())
	assert.Equal(t, want.IID, m2.board.FocusedMR().IID)
}

func TestModel_FetchSwap_KeepsSameMRSelected(t *testing.T) {
	m := selectSecondMR(t, makeModel(t, someMRs(), ""))
	want := m.Selected()
	require.Equal(t, 20, want.IID)

	// A refetched snapshot: same two MRs, reordered, plus a new third MR.
	mrs := someMRs()
	swapped := []domain.MergeRequest{mrs[1], mrs[0], {ID: 3, IID: 30, Author: testUserDave, ProjectPath: "org/gamma"}}
	next, _ := m.Update(FetchResultMsg{MRs: swapped})
	m2 := next.(Model)

	assert.Equal(t, want, m2.Selected(), "a fetch swap must not disturb the selected MR")
	require.NotNil(t, m2.board.FocusedMR())
	assert.Equal(t, want.IID, m2.board.FocusedMR().IID)
}

func TestModel_HeaderFilterState_CountsHiddenValuesPerDimension(t *testing.T) {
	m := &Model{
		viewMode:           domain.ViewMine,
		sprintFilterActive: true,
		filter: domain.FilterCriteria{
			Phases: map[domain.MRPhase]bool{
				domain.PhaseDraft:             false,
				domain.PhaseNeedsReview:       true,
				domain.PhaseNeedsAuthorAction: true,
				domain.PhaseReadyToMerge:      false,
			},
			ExcludedAssignees:  []string{"a", "b", "c"},
			ExcludedReviewers:  []string{"d", "e"},
			ExcludedTicketKeys: []string{"OD-1", "OD-2"},
			ExcludeTicketless:  true,
		},
	}

	assert.Equal(t, headerFilterState{
		Mine:      true,
		Sprint:    true,
		Columns:   2,
		Assignees: 3,
		Reviewers: 2,
		Tickets:   3, // two excluded keys plus "no ID"
	}, m.headerFilterState())
}

func TestModel_HeaderFilterState_CountsTheActiveViewsHiddenColumns(t *testing.T) {
	filter := domain.FilterCriteria{
		Phases: map[domain.MRPhase]bool{
			domain.PhaseDraft: false, domain.PhaseNeedsReview: true,
			domain.PhaseNeedsAuthorAction: true, domain.PhaseReadyToMerge: true,
		},
		Lanes: map[domain.Lane]bool{
			domain.LaneWorking: false, domain.LaneRework: false, domain.LaneWaitingForReviews: true,
			domain.LaneReviewing: true, domain.LaneApproved: true,
		},
	}

	team := &Model{viewMode: domain.ViewAll, currentUser: "me", filter: filter}
	pov := &Model{viewMode: domain.ViewMine, currentUser: "me", filter: filter}

	assert.Equal(t, 1, team.headerFilterState().Columns, "the team view counts hidden phases")
	assert.Equal(t, 2, pov.headerFilterState().Columns, "the point of view counts hidden lanes")
}

func TestModel_HeaderFilterState_ZeroFilterIsInactive(t *testing.T) {
	m := &Model{viewMode: domain.ViewAll}

	s := m.headerFilterState()
	assert.False(t, s.active(), "an unfiltered board must render no filter bar")
	assert.Zero(t, s.Columns, "a nil Phases map means every phase is shown")
}
