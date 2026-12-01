package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	attnMe       = "me"
	attnOther    = "other"
	attnApprover = "approver"
)

func reviewer(username string, state ReviewerState) ReviewerInfo {
	return ReviewerInfo{Username: username, State: state}
}

func approver(username string, state ReviewerState) ReviewerInfo {
	return ReviewerInfo{Username: username, State: state, IsApprover: true}
}

func TestRolesOf(t *testing.T) {
	tests := []struct {
		name string
		mr   MergeRequest
		want []Role
	}{
		{"unrelated", MergeRequest{Author: attnOther}, nil},
		{"author", MergeRequest{Author: attnMe}, []Role{RoleAuthor}},
		{"assignee", MergeRequest{Author: attnOther, Assignee: attnMe}, []Role{RoleAssignee}},
		{
			"author and assignee",
			MergeRequest{Author: attnMe, Assignee: attnMe},
			[]Role{RoleAuthor, RoleAssignee},
		},
		{
			"optional reviewer is still a reviewer",
			MergeRequest{Author: attnOther, Reviewers: []ReviewerInfo{
				reviewer(attnMe, ReviewerNotStarted), approver(attnApprover, ReviewerNotStarted),
			}},
			[]Role{RoleReviewer},
		},
		{
			"reviewer who commented is also a participant",
			MergeRequest{
				Author:       attnOther,
				Reviewers:    []ReviewerInfo{reviewer(attnMe, ReviewerCommented)},
				Participants: []Participant{{Username: attnMe}},
			},
			[]Role{RoleReviewer, RoleParticipant},
		},
		{
			"participant outside the reviewer list",
			MergeRequest{Author: attnOther, Participants: []Participant{{Username: attnMe}}},
			[]Role{RoleParticipant},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.mr.RolesOf(attnMe))
		})
	}
}

func TestRolesOf_EmptyUsernameHasNoRoles(t *testing.T) {
	assert.Empty(t, MergeRequest{Author: "", Assignee: ""}.RolesOf(""))
}

func TestRequiresReviewBy(t *testing.T) {
	tests := []struct {
		name string
		mr   MergeRequest
		want bool
	}{
		{"required approver", MergeRequest{Reviewers: []ReviewerInfo{
			approver(attnMe, ReviewerNotStarted), reviewer(attnOther, ReviewerNotStarted),
		}}, true},
		{"sole reviewer", MergeRequest{Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted)}}, true},
		{"sole reviewer beside approvers outside the reviewer list", MergeRequest{
			Approvers: []string{attnApprover},
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted)},
		}, true},
		{"one of two optional reviewers", MergeRequest{Reviewers: []ReviewerInfo{
			reviewer(attnMe, ReviewerNotStarted), reviewer(attnOther, ReviewerNotStarted),
		}}, false},
		{"not a reviewer", MergeRequest{Reviewers: []ReviewerInfo{reviewer(attnOther, ReviewerNotStarted)}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.mr.RequiresReviewBy(attnMe))
		})
	}
}

func TestConcerns(t *testing.T) {
	twoOptional := func(state ReviewerState) []ReviewerInfo {
		return []ReviewerInfo{reviewer(attnMe, state), reviewer(attnOther, ReviewerNotStarted)}
	}
	tests := []struct {
		name string
		mr   MergeRequest
		want bool
	}{
		{"author", MergeRequest{Author: attnMe}, true},
		{"assignee", MergeRequest{Author: attnOther, Assignee: attnMe}, true},
		{"unrelated", MergeRequest{Author: attnOther}, false},
		{"required approver", MergeRequest{Author: attnOther, Reviewers: []ReviewerInfo{
			approver(attnMe, ReviewerNotStarted), reviewer(attnOther, ReviewerNotStarted),
		}}, true},
		{"sole reviewer", MergeRequest{Author: attnOther, Reviewers: []ReviewerInfo{
			reviewer(attnMe, ReviewerNotStarted),
		}}, true},
		{"optional reviewer not started", MergeRequest{Author: attnOther, Reviewers: twoOptional(ReviewerNotStarted)}, false},
		{"optional reviewer commented", MergeRequest{Author: attnOther, Reviewers: twoOptional(ReviewerCommented)}, true},
		{"optional reviewer requested changes", MergeRequest{
			Author: attnOther, Reviewers: twoOptional(ReviewerRequestedChanges),
		}, true},
		{"optional reviewer approved", MergeRequest{Author: attnOther, Reviewers: twoOptional(ReviewerApproved)}, true},
		{"optional reviewer whose threads were resolved", MergeRequest{
			Author: attnOther, Reviewers: twoOptional(ReviewerNotStarted),
			Participants: []Participant{{Username: attnMe}},
		}, true},
		{"commenter outside the reviewer list", MergeRequest{
			Author: attnOther, Participants: []Participant{{Username: attnMe}},
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.mr.Concerns(attnMe))
		})
	}
}

func TestConcerns_EmptyUsername(t *testing.T) {
	assert.False(t, MergeRequest{Author: "", Participants: []Participant{{Username: ""}}}.Concerns(""))
}

func TestLaneFor_Owner(t *testing.T) {
	waiting := []ReviewerInfo{reviewer(attnOther, ReviewerNotStarted)}
	tests := []struct {
		name      string
		phase     MRPhase
		reviewers []ReviewerInfo
		want      Lane
	}{
		{"draft", PhaseDraft, waiting, LaneWorking},
		{"no reviewers", PhaseNeedsReview, nil, LaneWorking},
		{
			"reviewers commented", PhaseNeedsAuthorAction,
			[]ReviewerInfo{reviewer(attnOther, ReviewerCommented)},
			LaneRework,
		},
		{
			"changes requested", PhaseNeedsAuthorAction,
			[]ReviewerInfo{reviewer(attnOther, ReviewerRequestedChanges)},
			LaneRework,
		},
		{"waiting on reviewers", PhaseNeedsReview, waiting, LaneWaitingForReviews},
		{"approved", PhaseReadyToMerge, []ReviewerInfo{approver(attnOther, ReviewerApproved)}, LaneApproved},
	}
	for _, tt := range tests {
		for _, mr := range []MergeRequest{
			{Author: attnMe, Phase: tt.phase, Reviewers: tt.reviewers},
			{Author: attnOther, Assignee: attnMe, Phase: tt.phase, Reviewers: tt.reviewers},
		} {
			t.Run(tt.name, func(t *testing.T) {
				lane, ok := mr.LaneFor(attnMe)
				assert.True(t, ok)
				assert.Equal(t, tt.want, lane)
			})
		}
	}
}

func TestLaneFor_Reviewer(t *testing.T) {
	tests := []struct {
		name  string
		phase MRPhase
		me    ReviewerInfo
		want  Lane
	}{
		{"required, not started", PhaseNeedsReview, approver(attnMe, ReviewerNotStarted), LaneReviewing},
		{"re-review requested", PhaseNeedsReview, reviewer(attnMe, ReviewerReReviewRequested), LaneReviewing},
		{"left comments", PhaseNeedsAuthorAction, approver(attnMe, ReviewerCommented), LaneReviewing},
		{"asked for changes", PhaseNeedsAuthorAction, reviewer(attnMe, ReviewerRequestedChanges), LaneReviewing},
		{"approved, MR not yet approved", PhaseNeedsReview, reviewer(attnMe, ReviewerApproved), LaneApproved},
		{"approved, MR approved", PhaseReadyToMerge, approver(attnMe, ReviewerApproved), LaneApproved},
		{"draft, required", PhaseDraft, approver(attnMe, ReviewerNotStarted), LaneReviewing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mr := MergeRequest{
				Author: attnOther, Phase: tt.phase,
				Reviewers: []ReviewerInfo{tt.me, reviewer(attnApprover, ReviewerNotStarted)},
			}
			lane, ok := mr.LaneFor(attnMe)
			assert.True(t, ok)
			assert.Equal(t, tt.want, lane)
		})
	}
}

func TestAwaitsReviewFrom(t *testing.T) {
	tests := []struct {
		name  string
		phase MRPhase
		me    ReviewerInfo
		want  bool
	}{
		{"required, not started", PhaseNeedsReview, approver(attnMe, ReviewerNotStarted), true},
		{"optional, not started", PhaseNeedsReview, reviewer(attnMe, ReviewerNotStarted), false},
		{"re-review requested", PhaseNeedsReview, reviewer(attnMe, ReviewerReReviewRequested), true},
		{"left comments", PhaseNeedsAuthorAction, approver(attnMe, ReviewerCommented), false},
		{"asked for changes", PhaseNeedsAuthorAction, approver(attnMe, ReviewerRequestedChanges), false},
		{"approved", PhaseNeedsReview, approver(attnMe, ReviewerApproved), false},
		{"draft, re-review requested", PhaseDraft, reviewer(attnMe, ReviewerReReviewRequested), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mr := MergeRequest{
				Author: attnOther, Phase: tt.phase,
				Reviewers: []ReviewerInfo{tt.me, reviewer(attnApprover, ReviewerNotStarted)},
			}
			assert.Equal(t, tt.want, mr.AwaitsReviewFrom(attnMe))
		})
	}
}

func TestAwaitsReviewFrom_NeverOnOwnMR(t *testing.T) {
	mr := MergeRequest{
		Author: attnMe, Phase: PhaseNeedsReview,
		Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerReReviewRequested)},
	}
	assert.False(t, mr.AwaitsReviewFrom(attnMe))
}

func TestLaneFor_OptionalReviewerWithResolvedThreadsIsReviewing(t *testing.T) {
	mr := MergeRequest{
		Author: attnOther, Phase: PhaseNeedsReview,
		Reviewers:    []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted), reviewer(attnOther, ReviewerNotStarted)},
		Participants: []Participant{{Username: attnMe}},
	}
	lane, ok := mr.LaneFor(attnMe)
	assert.True(t, ok)
	assert.Equal(t, LaneReviewing, lane)
}

func TestLaneFor_ParticipantOutsideReviewerList(t *testing.T) {
	commented := MergeRequest{Author: attnOther, Phase: PhaseNeedsReview, Participants: []Participant{{Username: attnMe}}}
	approved := MergeRequest{
		Author: attnOther, Phase: PhaseNeedsReview,
		Participants: []Participant{{Username: attnMe, Approved: true}},
	}

	lane, ok := commented.LaneFor(attnMe)
	assert.True(t, ok)
	assert.Equal(t, LaneReviewing, lane)

	lane, ok = approved.LaneFor(attnMe)
	assert.True(t, ok)
	assert.Equal(t, LaneApproved, lane)
}

func TestLaneFor_OwnerWinsOverReviewer(t *testing.T) {
	mr := MergeRequest{
		Author: attnMe, Phase: PhaseNeedsReview,
		Reviewers: []ReviewerInfo{approver(attnMe, ReviewerNotStarted), approver(attnOther, ReviewerNotStarted)},
	}
	lane, ok := mr.LaneFor(attnMe)
	assert.True(t, ok)
	assert.Equal(t, LaneWaitingForReviews, lane)
}

func TestLaneFor_NotConcerned(t *testing.T) {
	_, ok := MergeRequest{Author: attnOther}.LaneFor(attnMe)
	assert.False(t, ok)
}

func TestNeedsAttention(t *testing.T) {
	tests := []struct {
		name string
		mr   MergeRequest
		want bool
	}{
		{"owner, reviewers commented", MergeRequest{
			Author: attnMe, Phase: PhaseNeedsAuthorAction,
			Reviewers: []ReviewerInfo{reviewer(attnOther, ReviewerCommented)},
		}, true},
		{"owner, approved", MergeRequest{Author: attnMe, Phase: PhaseReadyToMerge}, true},
		{"owner, waiting on reviewers", MergeRequest{
			Author: attnMe, Phase: PhaseNeedsReview,
			Reviewers: []ReviewerInfo{approver(attnApprover, ReviewerNotStarted)},
		}, false},
		{"owner, draft", MergeRequest{Author: attnMe, Phase: PhaseDraft}, false},
		{"required reviewer, not started", MergeRequest{
			Author: attnOther, Phase: PhaseNeedsReview,
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted)},
		}, true},
		{"optional reviewer, not started", MergeRequest{
			Author: attnOther, Phase: PhaseNeedsReview,
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted), approver(attnApprover, ReviewerNotStarted)},
		}, false},
		{"reviewer, requested changes", MergeRequest{
			Author: attnOther, Phase: PhaseNeedsAuthorAction,
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerRequestedChanges)},
		}, false},
		{"reviewer asked to re-review", MergeRequest{
			Author: attnOther, Phase: PhaseNeedsReview,
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerReReviewRequested), approver(attnApprover, ReviewerNotStarted)},
		}, true},
		{"reviewer on a draft", MergeRequest{
			Author: attnOther, Phase: PhaseDraft,
			Reviewers: []ReviewerInfo{reviewer(attnMe, ReviewerNotStarted)},
		}, false},
		{"no user", MergeRequest{Phase: PhaseReadyToMerge}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := attnMe
			if tt.name == "no user" {
				user = ""
			}
			assert.Equal(t, tt.want, tt.mr.NeedsAttention(user))
		})
	}
}

// ruledReviewMR has reviewers alice, in a rule needing her approval, and bob
// and carol, in a rule needing one approval of two: only alice is an approver.
func ruledReviewMR() MergeRequest {
	mr := MergeRequest{
		Phase: PhaseNeedsReview,
		Reviewers: []ReviewerInfo{
			{Username: testUsername, State: ReviewerNotStarted},
			{Username: testOther, State: ReviewerNotStarted},
			{Username: userCarol, State: ReviewerApproved},
		},
	}
	mr.ApplyApproverRules([]ApproverRule{
		{Name: testRuleLeads, Approvers: []string{testUsername}, ApprovalsRequired: 1},
		{Name: testRuleTeam, Approvers: []string{testOther, userCarol}, ApprovalsRequired: 1},
	})
	return mr
}

func TestNeedsReviewBy_OptionalRuleMemberIsNotAskedToReview(t *testing.T) {
	mr := ruledReviewMR()

	assert.True(t, mr.NeedsReviewBy(testUsername), "alice's approval is required")
	assert.False(t, mr.NeedsReviewBy(testOther), "bob's approval is optional and he has not started")
}

func TestConcerns_OptionalRuleMemberWhoNeverReviewedIsNotConcerned(t *testing.T) {
	mr := ruledReviewMR()

	assert.True(t, mr.Concerns(testUsername), "alice's approval is required")
	assert.False(t, mr.Concerns(testOther), "bob's approval is optional and he has not started")
	assert.True(t, mr.Concerns(userCarol), "carol approved, so she participated")
}

func TestClassifyPhase_OptionalApprovalIsNotAwaited(t *testing.T) {
	mr := ruledReviewMR()
	mr.Reviewers[0].State = ReviewerApproved

	assert.Equal(t, PhaseReadyToMerge, ClassifyPhase(false, true, mr.Reviewers),
		"alice approved; bob's optional approval does not hold the MR back")
}
