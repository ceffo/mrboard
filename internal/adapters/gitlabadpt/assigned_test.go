package gitlabadpt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	pkggitlab "github.com/ceffo/mrboard/pkg/gitlab"
)

const testOutsideProject = "elsewhere/tool"

// outsiderMR is an MR in a project no source covers, authored by someone
// outside the team.
func outsiderMR() pkggitlab.GQLMergeRequest {
	mr := gqlMR("gid://gitlab/Project/9", "5", testOutsideProject)
	mr.Author.Username = "outsider"
	return mr
}

func assignedAdapter(client *fakeFetchClient) *GitLabAdapter {
	return New(client, Config{
		Sources:           []mrsvc.Source{{Type: mrsvc.SourceTypeUser, IDs: []string{testUserPriya}}},
		ReviewerUsernames: []string{testUserAlice},
		AssigneeUsername:  testUserAlice,
	})
}

func TestFetchAll_AssignedMRs_ListsTheUsersAssignmentsInAnyProject(t *testing.T) {
	client := newFakeFetchClient()
	client.userMRs[testUserPriya] = []pkggitlab.GQLMergeRequest{gqlMR("gid://gitlab/Project/1", "1", testProjectOne)}
	client.assignedMRs[testUserAlice] = []pkggitlab.GQLMergeRequest{outsiderMR()}

	mrs, errs := assignedAdapter(client).FetchAll(context.Background(), mrsvc.FetchOptions{IncludeAssignedMRs: true})

	assert.Empty(t, errs)
	got := byMRKey(mrs)
	require.Len(t, got, 2)
	assert.Contains(t, got, domain.MRKey{ProjectID: 9, IID: 5})
}

func TestFetchAll_AssignedMRs_OffListsNone(t *testing.T) {
	client := newFakeFetchClient()
	client.assignedMRs[testUserAlice] = []pkggitlab.GQLMergeRequest{outsiderMR()}

	mrs, errs := assignedAdapter(client).FetchAll(context.Background(), mrsvc.FetchOptions{})

	assert.Empty(t, errs)
	assert.Empty(t, mrs)
}

// An MR the user is assigned to is theirs, even when a reviewer listing also
// returns it: it must not be marked reviewer-sourced, or turning reviewer MRs
// off would hide it.
func TestFetchAll_AssignedMRs_AreNotReviewerSourced(t *testing.T) {
	client := newFakeFetchClient()
	client.assignedMRs[testUserAlice] = []pkggitlab.GQLMergeRequest{outsiderMR()}
	client.reviewerMRs[testUserAlice] = []pkggitlab.GQLMergeRequest{outsiderMR()}

	mrs, errs := assignedAdapter(client).FetchAll(context.Background(), mrsvc.FetchOptions{
		IncludeAssignedMRs: true, IncludeReviewerMRs: true,
	})

	assert.Empty(t, errs)
	require.Len(t, mrs, 1)
	assert.False(t, mrs[0].ReviewerSource)
}

func TestFetchAll_AssignedMRs_NoAssigneeListsNone(t *testing.T) {
	client := newFakeFetchClient()
	client.assignedMRs[""] = []pkggitlab.GQLMergeRequest{outsiderMR()}
	adapter := New(client, Config{})

	mrs, errs := adapter.FetchAll(context.Background(), mrsvc.FetchOptions{IncludeAssignedMRs: true})

	assert.Empty(t, errs)
	assert.Empty(t, mrs)
}

func TestFetchAll_MergedSince_ListsAssignedMRs(t *testing.T) {
	client := newFakeFetchClient()
	client.merged = map[string][]pkggitlab.GQLMergeRequest{
		"assigned:" + testUserAlice: {
			mergedGQLMR("gid://gitlab/Project/9", "5", testOutsideProject, "2026-10-14T00:00:00Z"),
		},
	}

	mrs, errs := assignedAdapter(client).FetchAll(context.Background(), mrsvc.FetchOptions{
		MergedSince: testSprintStart, IncludeAssignedMRs: true, IncludeReviewerMRs: true,
	})

	assert.Empty(t, errs)
	assert.Contains(t, client.mergedCalls, "assigned:"+testUserAlice)
	require.Len(t, mrs, 1)
	assert.False(t, mrs[0].ReviewerSource, "an assigned merged MR is the board's own")
}

func TestFetchAll_MergedSince_AssignedOffSkipsTheListing(t *testing.T) {
	client := newFakeFetchClient()

	_, errs := assignedAdapter(client).FetchAll(context.Background(), mrsvc.FetchOptions{MergedSince: testSprintStart})

	assert.Empty(t, errs)
	assert.NotContains(t, client.mergedCalls, "assigned:"+testUserAlice)
}
