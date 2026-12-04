package mrsvc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
)

// helpers

const (
	userAlice    = "alice"
	userBob      = "bob"
	userCarol    = "carol"
	sortAssignee = "assignee"
	sortAge      = "age"
	sortRepoID   = "repo_iid"
	ticketOD100  = "OD-100"
)

func mr(
	id int, assignee, repo string, iid int, created time.Time, reviewers ...domain.ReviewerInfo,
) domain.MergeRequest {
	return domain.MergeRequest{
		ID:          id,
		IID:         iid,
		Author:      assignee, // kept equal to Assignee for test simplicity
		Assignee:    assignee,
		ProjectPath: repo,
		CreatedAt:   created,
		Reviewers:   reviewers,
	}
}

// reviewer builds a ReviewerInfo for alice (the fixed test user) in the given state.
func reviewer(state domain.ReviewerState) domain.ReviewerInfo {
	return domain.ReviewerInfo{Username: userAlice, State: state}
}

func ids(mrs []domain.MergeRequest) []int {
	out := make([]int, len(mrs))
	for i, mr := range mrs {
		out[i] = mr.ID
	}
	return out
}

func iids(mrs []domain.MergeRequest) []int {
	out := make([]int, len(mrs))
	for i, mr := range mrs {
		out[i] = mr.IID
	}
	return out
}

func assignees(mrs []domain.MergeRequest) []string {
	out := make([]string, len(mrs))
	for i, mr := range mrs {
		out[i] = mr.Assignee
	}
	return out
}

var (
	t0 = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 = t0.Add(24 * time.Hour)
	t2 = t0.Add(48 * time.Hour)
)

// FilterAndSort — my-view filtering

func TestFilterAndSort_MyViewOff_ReturnsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 1, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: false, CurrentUser: userAlice})
	assert.Len(t, got, 2)
}

func TestFilterAndSort_MyViewOn_FiltersByAssignee(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 1, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	require.Len(t, got, 1)
	assert.Equal(t, userAlice, got[0].Assignee)
}

func TestFilterAndSort_MyViewOn_IncludesReviewerInAnyState(t *testing.T) {
	states := []domain.ReviewerState{
		domain.ReviewerNotStarted, domain.ReviewerReReviewRequested,
		domain.ReviewerCommented, domain.ReviewerApproved,
	}
	for _, state := range states {
		t.Run(state.String(), func(t *testing.T) {
			mrs := []domain.MergeRequest{mr(1, userBob, "repo/a", 1, t0, reviewer(state))}
			got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
			assert.Len(t, got, 1)
		})
	}
}

func TestFilterAndSort_MyViewOn_ExcludesUnrelatedMR(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userBob, "repo/a", 1, t0, domain.ReviewerInfo{Username: userCarol, State: domain.ReviewerNotStarted}),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	assert.Empty(t, got)
}

func TestFilterAndSort_MyViewOn_ApproversAssigned_ExcludesNonApproverReviewer(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, "bob", "repo/a", 1, t0,
			domain.ReviewerInfo{Username: userAlice, State: domain.ReviewerNotStarted, IsApprover: false},
			domain.ReviewerInfo{Username: userBob, State: domain.ReviewerNotStarted, IsApprover: true},
		),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	assert.Empty(t, got, "alice is a reviewer but not an approver")
}

func TestFilterAndSort_MyViewOn_ApproversAssigned_IncludesApproverReviewer(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, "bob", "repo/a", 1, t0,
			domain.ReviewerInfo{Username: userAlice, State: domain.ReviewerApproved, IsApprover: true},
			domain.ReviewerInfo{Username: userBob, State: domain.ReviewerNotStarted, IsApprover: true},
		),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	assert.Len(t, got, 1, "alice is an approver, in any state")
}

func TestFilterAndSort_MyViewOn_ApproversAssigned_AssigneeStillIncluded(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0,
			domain.ReviewerInfo{Username: userBob, State: domain.ReviewerNotStarted, IsApprover: true},
		),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	assert.Len(t, got, 1, "alice is the assignee")
}

func TestFilterAndSort_MyViewOn_ApproversAssigned_AuthorStillIncluded(t *testing.T) {
	mrs := []domain.MergeRequest{
		{
			ID: 1, IID: 1, ProjectPath: "repo/a", Author: userAlice, Assignee: "",
			Reviewers: []domain.ReviewerInfo{{Username: userBob, State: domain.ReviewerNotStarted, IsApprover: true}},
		},
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: userAlice})
	assert.Len(t, got, 1, "alice authored it; it stays visible while waiting on reviewers")
}

func TestFilterAndSort_MyViewOn_EmptyUserReturnsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 1, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{MyView: true, CurrentUser: ""})
	assert.Len(t, got, 2)
}

// FilterAndSort — sort by repo_iid

func TestFilterAndSort_SortRepoIID_Ascending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(2, userBob, "repo/b", 5, t0),
		mr(1, userAlice, "repo/a", 10, t0),
		mr(3, userCarol, "repo/a", 2, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortRepoID})
	want := []int{2, 10, 5} // repo/a IID 2, repo/a IID 10, repo/b IID 5
	assert.Equal(t, want, iids(got))
}

func TestFilterAndSort_SortRepoIID_Descending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(3, userCarol, "repo/a", 2, t0),
		mr(1, userAlice, "repo/a", 10, t0),
		mr(2, userBob, "repo/b", 5, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortRepoID, SortDesc: true})
	want := []int{5, 10, 2}
	assert.Equal(t, want, iids(got))
}

// FilterAndSort — sort by assignee

func TestFilterAndSort_SortAssignee_Ascending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, "carol", "repo/a", 1, t0),
		mr(2, "alice", "repo/b", 2, t0),
		mr(3, "bob", "repo/c", 3, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortAssignee})
	wantAssignees := []string{"alice", "bob", "carol"}
	assert.Equal(t, wantAssignees, assignees(got))
}

func TestFilterAndSort_SortAssignee_Descending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, "carol", "repo/b", 2, t0),
		mr(3, "bob", "repo/c", 3, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortAssignee, SortDesc: true})
	wantAssignees := []string{"carol", "bob", "alice"}
	assert.Equal(t, wantAssignees, assignees(got))
}

// FilterAndSort — sort by age

func TestFilterAndSort_SortAge_Ascending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t2),
		mr(2, userBob, "repo/b", 2, t0),
		mr(3, userCarol, "repo/c", 3, t1),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortAge})
	wantIDs := []int{1, 3, 2} // t2, t1, t0 — youngest (smallest age) first
	assert.Equal(t, wantIDs, ids(got))
}

func TestFilterAndSort_SortAge_Descending(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t2),
		mr(2, userBob, "repo/b", 2, t0),
		mr(3, userCarol, "repo/c", 3, t1),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortAge, SortDesc: true})
	wantIDs := []int{2, 3, 1} // t0, t1, t2 — oldest (largest age) first
	assert.Equal(t, wantIDs, ids(got))
}

// FilterAndSort — multi-select excluded Assignees

func TestFilterAndSort_ExcludedAssignees_SingleMatchHidesIt(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 2, t0),
		mr(3, userCarol, "repo/c", 3, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedAssignees: []string{userAlice}})
	assert.ElementsMatch(t, []int{2, 3}, ids(got))
}

func TestFilterAndSort_ExcludedAssignees_MultiMatchHidesBoth(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 2, t0),
		mr(3, userCarol, "repo/c", 3, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedAssignees: []string{userAlice, userBob}})
	require.Len(t, got, 1)
	assert.Equal(t, userCarol, got[0].Assignee)
}

func TestFilterAndSort_ExcludedAssignees_EmptyShowsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 2, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedAssignees: nil})
	assert.Len(t, got, 2)
}

func TestFilterAndSort_ExcludedAssignees_HidesOwnMRsWhenCurrentUserExcluded(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userAlice, "repo/a", 1, t0),
		mr(2, userBob, "repo/b", 2, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedAssignees: []string{userAlice}, CurrentUser: userAlice})
	require.Len(t, got, 1)
	assert.Equal(t, userBob, got[0].Assignee)
}

// FilterAndSort — multi-select excluded Reviewers

func TestFilterAndSort_ExcludedReviewers_SingleMatchHidesIt(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userBob, "repo/a", 1, t0, domain.ReviewerInfo{Username: userAlice, State: domain.ReviewerNotStarted}),
		mr(2, userCarol, "repo/b", 2, t0, domain.ReviewerInfo{Username: userBob, State: domain.ReviewerNotStarted}),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedReviewers: []string{userAlice}})
	require.Len(t, got, 1)
	assert.Equal(t, 2, got[0].IID)
}

func TestFilterAndSort_ExcludedReviewers_MultiMatchHidesBoth(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userBob, "repo/a", 1, t0, domain.ReviewerInfo{Username: userAlice, State: domain.ReviewerNotStarted}),
		mr(2, userCarol, "repo/b", 2, t0, domain.ReviewerInfo{Username: userBob, State: domain.ReviewerNotStarted}),
		mr(3, userAlice, "repo/c", 3, t0, domain.ReviewerInfo{Username: userCarol, State: domain.ReviewerNotStarted}),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedReviewers: []string{userAlice, userBob}})
	require.Len(t, got, 1)
	assert.Equal(t, 3, got[0].IID)
}

func TestFilterAndSort_ExcludedReviewers_EmptyShowsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, userBob, "repo/a", 1, t0, domain.ReviewerInfo{Username: userAlice, State: domain.ReviewerNotStarted}),
		mr(2, userCarol, "repo/b", 2, t0),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedReviewers: nil})
	assert.Len(t, got, 2)
}

// FilterAndSort — Issue ID (ticket key)

func mrTitled(id int, title, repo string, iid int) domain.MergeRequest {
	return domain.MergeRequest{ID: id, IID: iid, ProjectPath: repo, Title: title, CreatedAt: t0}
}

func TestAuthorAndTicketScopesUseExistingFilters(t *testing.T) {
	mrs := []domain.MergeRequest{
		{ID: 1, IID: 1, Title: "feat(od-100): assigned", Author: userBob, Assignee: userAlice},
		{ID: 2, IID: 2, Title: "feat(OD-100): unassigned", Author: userAlice},
		{ID: 3, IID: 3, Title: "feat(OD-100): reassigned", Author: userAlice, Assignee: userBob},
		{ID: 4, IID: 4, Title: "feat(OD-1000): different ticket", Author: userAlice},
	}
	matcher := domain.NewTicketKeyMatcher(true)
	opts := mrsvc.FilterOptions{OnlyAuthor: userAlice, OnlyTicketKey: ticketOD100, KeyMatcher: matcher}
	assert.Equal(t, []int{1, 2}, ids(mrsvc.FilterAndSort(mrs, opts)))

	loadOpts := mrsvc.LoadOptions{
		SprintStart: t0,
		SprintKeys:  map[string]bool{ticketOD100: true},
		KeyMatcher:  matcher,
		Filter:      opts,
	}
	load := mrsvc.ComputeLoad(mrs, loadOpts)
	assert.Equal(t, 2, load.MRCount)
	assert.Equal(t, 3, load.PopulationCount)

	opts.ExcludedTicketKeys = []string{ticketOD100}
	assert.Empty(t, mrsvc.FilterAndSort(mrs, opts))
	loadOpts.Filter = opts
	assert.Zero(t, mrsvc.ComputeLoad(mrs, loadOpts).MRCount)
}

func TestFilterAndSort_ExcludedTicketKeys_SingleMatchHidesIt(t *testing.T) {
	matcher := domain.NewTicketKeyMatcher(false)
	mrs := []domain.MergeRequest{
		mrTitled(1, "feat(OD-100): a", "repo/a", 1),
		mrTitled(2, "feat(OD-200): b", "repo/b", 2),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludedTicketKeys: []string{ticketOD100}, KeyMatcher: matcher})
	require.Len(t, got, 1)
	assert.Equal(t, 2, got[0].IID)
}

func TestFilterAndSort_ExcludeTicketless_HidesUntitledOnly(t *testing.T) {
	matcher := domain.NewTicketKeyMatcher(false)
	mrs := []domain.MergeRequest{
		mrTitled(1, "feat(OD-100): a", "repo/a", 1),
		mrTitled(2, "chore: cleanup", "repo/b", 2),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{ExcludeTicketless: true, KeyMatcher: matcher})
	require.Len(t, got, 1)
	assert.Equal(t, 1, got[0].IID)
}

func TestFilterAndSort_ExcludedTicketKeys_EmptyAndTicketlessNotExcludedShowsAll(t *testing.T) {
	matcher := domain.NewTicketKeyMatcher(false)
	mrs := []domain.MergeRequest{
		mrTitled(1, "feat(OD-100): a", "repo/a", 1),
		mrTitled(2, "chore: cleanup", "repo/b", 2),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{KeyMatcher: matcher})
	assert.Len(t, got, 2)
}

func TestFilterAndSort_ExcludedTicketKeys_AndTicketlessCombineWithOr(t *testing.T) {
	matcher := domain.NewTicketKeyMatcher(false)
	mrs := []domain.MergeRequest{
		mrTitled(1, "feat(OD-100): a", "repo/a", 1),
		mrTitled(2, "feat(OD-200): b", "repo/b", 2),
		mrTitled(3, "chore: cleanup", "repo/c", 3),
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{
		ExcludedTicketKeys: []string{ticketOD100}, ExcludeTicketless: true, KeyMatcher: matcher,
	})
	require.Len(t, got, 1)
	assert.Equal(t, 2, got[0].IID)
}

// FilterAndSort — sprint filter

func TestFilterAndSort_SprintFilter_IncludesOnlySprintMRs(t *testing.T) {
	mrs := []domain.MergeRequest{
		{ID: 1, IID: 1, Title: "feat(OD-100): in sprint"},
		{ID: 2, IID: 2, Title: "feat(OD-200): also in sprint"},
		{ID: 3, IID: 3, Title: "fix: no jira id"},
		{ID: 4, IID: 4, Title: "feat(OD-999): not in sprint"},
	}
	sprintKeys := map[string]bool{ticketOD100: true, "OD-200": true}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SprintFilter: true, SprintKeys: sprintKeys})
	assert.Len(t, got, 2)
}

func TestFilterAndSort_SprintFilter_CaseInsensitiveMatchesRegardlessOfTitleCase(t *testing.T) {
	mrs := []domain.MergeRequest{{ID: 1, IID: 1, Title: "fix(od-500): lowercase title key"}}
	sprintKeys := map[string]bool{"OD-500": true}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{
		SprintFilter: true, SprintKeys: sprintKeys, KeyMatcher: domain.NewTicketKeyMatcher(true),
	})
	assert.Len(t, got, 1, "lowercase title key should match the uppercase sprint key")
}

func TestFilterAndSort_SprintFilter_CaseSensitiveRequiresExactCase(t *testing.T) {
	mrs := []domain.MergeRequest{{ID: 1, IID: 1, Title: "fix(od-500): lowercase title key"}}
	sprintKeys := map[string]bool{"OD-500": true}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{
		SprintFilter: true, SprintKeys: sprintKeys, KeyMatcher: domain.NewTicketKeyMatcher(false),
	})
	assert.Empty(t, got, "a differently-cased title key must not match when case-sensitive")
}

func TestFilterAndSort_SprintFilter_OffShowsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		{ID: 1, IID: 1, Title: "feat(OD-100): in sprint"},
		{ID: 2, IID: 2, Title: "feat(OD-999): not in sprint"},
	}
	sprintKeys := map[string]bool{ticketOD100: true}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SprintFilter: false, SprintKeys: sprintKeys})
	assert.Len(t, got, 2, "SprintFilter is off")
}

func TestFilterAndSort_SprintFilter_NilKeysShowsAll(t *testing.T) {
	mrs := []domain.MergeRequest{
		{ID: 1, IID: 1, Title: "feat(OD-100): some mr"},
		{ID: 2, IID: 2, Title: "fix: no jira id"},
	}
	got := mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SprintFilter: true, SprintKeys: nil})
	assert.Len(t, got, 2, "SprintKeys is nil")
}

// FilterAndSort — does not mutate input

func TestFilterAndSort_DoesNotMutateInput(t *testing.T) {
	mrs := []domain.MergeRequest{
		mr(1, "carol", "repo/a", 1, t0),
		mr(2, "alice", "repo/b", 2, t0),
	}
	original := make([]domain.MergeRequest, len(mrs))
	copy(original, mrs)
	mrsvc.FilterAndSort(mrs, mrsvc.FilterOptions{SortField: sortAssignee})
	assert.Equal(t, original, mrs, "input slice was mutated")
}

func TestFilterAndSort_PhasesNarrowOpenMRsOnly(t *testing.T) {
	open := domain.MergeRequest{IID: 1, Phase: domain.PhaseDraft}
	openKept := domain.MergeRequest{IID: 2, Phase: domain.PhaseReadyToMerge}
	merged := domain.MergeRequest{IID: 3, Phase: domain.PhaseDraft, MergedAt: time.Now()}

	got := mrsvc.FilterAndSort([]domain.MergeRequest{open, openKept, merged}, mrsvc.FilterOptions{
		Phases:    map[domain.MRPhase]bool{domain.PhaseReadyToMerge: true},
		SortField: sortRepoID,
	})

	require.Len(t, got, 2)
	assert.Equal(t, 2, got[0].IID)
	assert.Equal(t, 3, got[1].IID, "a merged MR has no phase, so the phase filter keeps it")
}

func TestFilterAndSort_PointOfViewIgnoresPhases(t *testing.T) {
	draft := domain.MergeRequest{IID: 1, Author: "me", Phase: domain.PhaseDraft}
	ready := domain.MergeRequest{IID: 2, Author: "me", Phase: domain.PhaseReadyToMerge}

	got := mrsvc.FilterAndSort([]domain.MergeRequest{draft, ready}, mrsvc.FilterOptions{
		MyView:      true,
		CurrentUser: "me",
		Phases:      map[domain.MRPhase]bool{domain.PhaseReadyToMerge: true},
		SortField:   sortRepoID,
	})

	assert.Len(t, got, 2, "the point of view shows lanes, so the phase columns hide nothing")
}

func TestFilterAndSort_PointOfViewLanesNarrowOpenMRsOnly(t *testing.T) {
	working := domain.MergeRequest{IID: 1, Author: "me", Phase: domain.PhaseDraft}
	approved := domain.MergeRequest{IID: 2, Author: "me", Phase: domain.PhaseReadyToMerge}
	merged := domain.MergeRequest{IID: 3, Author: "me", Phase: domain.PhaseDraft, MergedAt: time.Now()}

	got := mrsvc.FilterAndSort([]domain.MergeRequest{working, approved, merged}, mrsvc.FilterOptions{
		MyView:      true,
		CurrentUser: "me",
		Lanes:       map[domain.Lane]bool{domain.LaneApproved: true},
		SortField:   sortRepoID,
	})

	require.Len(t, got, 2)
	assert.Equal(t, 2, got[0].IID)
	assert.Equal(t, 3, got[1].IID, "a merged MR has no lane, so the lane filter keeps it")
}

func TestFilterAndSort_TeamViewIgnoresLanes(t *testing.T) {
	draft := domain.MergeRequest{IID: 1, Author: "me", Phase: domain.PhaseDraft}
	ready := domain.MergeRequest{IID: 2, Author: "me", Phase: domain.PhaseReadyToMerge}

	got := mrsvc.FilterAndSort([]domain.MergeRequest{draft, ready}, mrsvc.FilterOptions{
		Lanes:     map[domain.Lane]bool{domain.LaneApproved: true},
		SortField: sortRepoID,
	})

	assert.Len(t, got, 2, "the team view shows phases, so the lane columns hide nothing")
}
