package gitlabadpt

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	pkggitlab "github.com/ceffo/mrboard/pkg/gitlab"
)

const phase2TestReviewer = "moncef"

func gqlMRWithIID(iid string) pkggitlab.GQLMergeRequest {
	mr := pkggitlab.GQLMergeRequest{}
	mr.IID = iid
	return mr
}

func TestChunkGQLMRs(t *testing.T) {
	cases := []struct {
		name      string
		count     int
		size      int
		wantSizes []int
	}{
		{name: "empty", count: 0, size: 12, wantSizes: nil},
		{name: "under one chunk", count: 5, size: 12, wantSizes: []int{5}},
		{name: "exact multiple", count: 24, size: 12, wantSizes: []int{12, 12}},
		{name: "remainder", count: 16, size: 12, wantSizes: []int{12, 4}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mrs := make([]pkggitlab.GQLMergeRequest, tc.count)
			for i := range mrs {
				mrs[i] = gqlMRWithIID(string(rune('a' + i)))
			}

			chunks := chunkGQLMRs(mrs, tc.size)

			require.Len(t, chunks, len(tc.wantSizes), "want chunk count")
			for i, wantSize := range tc.wantSizes {
				assert.Len(t, chunks[i], wantSize, "chunk %d size", i)
			}
		})
	}
}

func TestChunkGQLMRs_PreservesOrder(t *testing.T) {
	mrs := []pkggitlab.GQLMergeRequest{gqlMRWithIID("1"), gqlMRWithIID("2"), gqlMRWithIID("3")}

	chunks := chunkGQLMRs(mrs, 2)

	require.Len(t, chunks, 2, "want 2 chunks")
	assert.Equal(t, []string{"1", "2"}, []string{chunks[0][0].IID, chunks[0][1].IID}, "first chunk order")
	assert.Equal(t, "3", chunks[1][0].IID, "second chunk order")
}

func gqlMRWithApprovedBy(projectID, iid string, updatedAt time.Time, approvedBy ...string) pkggitlab.GQLMergeRequest {
	mr := pkggitlab.GQLMergeRequest{IID: iid, UpdatedAt: updatedAt.Format(time.RFC3339)}
	mr.Project.ID = "gid://gitlab/Project/" + projectID
	for _, u := range approvedBy {
		mr.ApprovedBy.Nodes = append(mr.ApprovedBy.Nodes, pkggitlab.GQLUser{Username: u})
	}
	return mr
}

func withLiveReviewers(mr pkggitlab.GQLMergeRequest, usernames ...string) pkggitlab.GQLMergeRequest {
	for _, u := range usernames {
		mr.Reviewers.Nodes = append(mr.Reviewers.Nodes, pkggitlab.GQLReviewer{GQLUser: pkggitlab.GQLUser{Username: u}})
	}
	return mr
}

func cachedMRWithReviewers(
	projectID, iid int, updatedAt time.Time, reviewers ...domain.ReviewerInfo,
) domain.MergeRequest {
	return domain.MergeRequest{
		ProjectID: projectID, IID: iid, UpdatedAt: updatedAt, NonDraftSince: updatedAt, Reviewers: reviewers,
	}
}

func TestDiffGQLStage_MatchingUpdatedAtAndApprovedByIsUnchanged(t *testing.T) {
	updatedAt := time.Date(2026, 9, 10, 14, 54, 48, 0, time.UTC)
	mrs := []pkggitlab.GQLMergeRequest{
		withLiveReviewers(gqlMRWithApprovedBy("1", "858", updatedAt, "mtherreault"), "mtherreault", phase2TestReviewer),
	}
	previous := []domain.MergeRequest{
		cachedMRWithReviewers(1, 858, updatedAt,
			domain.ReviewerInfo{Username: "mtherreault", State: domain.ReviewerApproved},
			domain.ReviewerInfo{Username: phase2TestReviewer, State: domain.ReviewerNotStarted},
		),
	}

	unchanged, changed, _ := diffGQLStage(mrs, previous, nil)

	assert.Len(t, unchanged, 1, "same updatedAt, reviewers and approvedBy set: reuse cache")
	assert.Empty(t, changed)
}

func TestDiffGQLStage_ApprovalWithUnchangedUpdatedAtIsStillChanged(t *testing.T) {
	// Regression: GitLab does not bump an MR's updatedAt when someone approves
	// it, so a fresh approval can arrive with updatedAt still matching the
	// cache. approvedBy must independently force a refetch — see MR 858.
	updatedAt := time.Date(2026, 9, 10, 14, 54, 48, 0, time.UTC)
	mrs := []pkggitlab.GQLMergeRequest{
		withLiveReviewers(
			gqlMRWithApprovedBy("1", "858", updatedAt, "mtherreault", phase2TestReviewer),
			"mtherreault", phase2TestReviewer,
		),
	}
	previous := []domain.MergeRequest{
		cachedMRWithReviewers(1, 858, updatedAt,
			domain.ReviewerInfo{Username: "mtherreault", State: domain.ReviewerApproved},
			domain.ReviewerInfo{Username: phase2TestReviewer, State: domain.ReviewerNotStarted},
		),
	}

	unchanged, changed, _ := diffGQLStage(mrs, previous, nil)

	assert.Empty(t, unchanged)
	require.Len(t, changed, 1, "approvedBy grew even though updatedAt didn't move: must refetch")
	assert.Equal(t, "858", changed[0].IID)
}

func TestDiffGQLStage_ReviewerChangeWithUnchangedUpdatedAtIsStillChanged(t *testing.T) {
	// A reviewer set that changed without moving updatedAt must not be hidden by
	// the cache: a cached "no reviewers" MR would otherwise look eligible for an
	// automatic reviewer write although it has reviewers on GitLab.
	updatedAt := time.Date(2026, 9, 10, 14, 54, 48, 0, time.UTC)
	cases := []struct {
		name   string
		cached []domain.ReviewerInfo
		live   []string
	}{
		{name: "reviewer added", cached: nil, live: []string{phase2TestReviewer}},
		{
			name:   "reviewer swapped",
			cached: []domain.ReviewerInfo{{Username: phase2TestReviewer}},
			live:   []string{"someone-else"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mrs := []pkggitlab.GQLMergeRequest{withLiveReviewers(gqlMRWithApprovedBy("1", "5", updatedAt), tc.live...)}
			previous := []domain.MergeRequest{cachedMRWithReviewers(1, 5, updatedAt, tc.cached...)}

			unchanged, changed, _ := diffGQLStage(mrs, previous, nil)

			assert.Empty(t, unchanged)
			assert.Len(t, changed, 1, "reviewer set differs from cache: must refetch")
		})
	}
}

func TestDiffGQLStage_UnknownDraftTimeIsChanged(t *testing.T) {
	updatedAt := time.Date(2026, 9, 10, 14, 54, 48, 0, time.UTC)
	cases := []struct {
		name          string
		draft         bool
		cached        domain.MergeRequest
		wantUnchanged int
	}{
		{"snapshot without draft times", false, domain.MergeRequest{}, 0},
		{"drafted since the snapshot", true, domain.MergeRequest{NonDraftSince: updatedAt}, 0},
		{"undrafted since the snapshot", false, domain.MergeRequest{DraftSince: updatedAt}, 0},
		{"still a draft", true, domain.MergeRequest{DraftSince: updatedAt}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			live := gqlMRWithApprovedBy("2", "858", updatedAt)
			live.Draft = tc.draft
			tc.cached.ProjectID, tc.cached.IID, tc.cached.UpdatedAt = 2, 858, updatedAt

			unchanged, changed, _ := diffGQLStage(
				[]pkggitlab.GQLMergeRequest{live}, []domain.MergeRequest{tc.cached}, nil)

			assert.Len(t, unchanged, tc.wantUnchanged)
			assert.Len(t, changed, 1-tc.wantUnchanged)
		})
	}
}

// An approval-rule edit does not move updatedAt, so a promotion is dated on a
// cache hit, and later fetches keep the date.
func TestFetchAll_DatesAnApproverPromotionOnce(t *testing.T) {
	client := newFakeFetchClient()
	live := gqlMR("gid://gitlab/Project/123", "42", "group/project")
	live.Reviewers.Nodes = []pkggitlab.GQLReviewer{gqlReviewer(testUserBob, testUserBobName)}
	live.ApprovalState.Rules = []pkggitlab.GQLApprovalRule{gqlApprovalRule(approversRuleName, testUserBob)}
	client.userMRs[testUserPriya] = []pkggitlab.GQLMergeRequest{live}
	updatedAt, err := time.Parse(time.RFC3339, live.UpdatedAt)
	require.NoError(t, err)
	previous := []domain.MergeRequest{cachedMRWithReviewers(123, 42, updatedAt,
		domain.ReviewerInfo{Username: testUserBob, ReviewDueSince: updatedAt})}
	adapter := New(client, Config{Sources: []mrsvc.Source{{Type: mrsvc.SourceTypeUser, IDs: []string{testUserPriya}}}})
	before := time.Now()

	first, errs := adapter.FetchAll(context.Background(), mrsvc.FetchOptions{Previous: previous})
	require.Empty(t, errs)
	require.Len(t, first, 1)
	second, errs := adapter.FetchAll(context.Background(), mrsvc.FetchOptions{Previous: first})
	require.Empty(t, errs)
	require.Len(t, second, 1)

	promoted := first[0].Reviewers[0]
	assert.False(t, promoted.ApproverSince.Before(before))
	assert.Equal(t, promoted.ApproverSince, promoted.WaitingSince)
	assert.Equal(t, promoted, second[0].Reviewers[0], "the date is set once")
	assert.Zero(t, client.batchCalls)
}
