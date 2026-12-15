package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testUsername = "alice"
	testOther    = "bob"
)

var (
	evT0 = time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	evT1 = evT0.Add(1 * time.Hour)
	evT2 = evT0.Add(2 * time.Hour)
	evT3 = evT0.Add(3 * time.Hour)
)

func singleReviewer() []ReviewerInfo {
	return []ReviewerInfo{{Username: testUsername, Name: testUsername}}
}

// TestDeriveReviewerInfos_SingleReviewer exercises the state machine through the
// public DeriveReviewerInfos API using a single reviewer and hand-crafted event slices.
func TestDeriveReviewerInfos_SingleReviewer(t *testing.T) {
	cases := []struct {
		name       string
		approvedBy map[string]bool
		events     []DiscussionEvent
		wantState  ReviewerState
	}{
		{
			name:      "not started — no events",
			events:    nil,
			wantState: ReviewerNotStarted,
		},
		{
			name:       "approved flag with no events",
			approvedBy: map[string]bool{testUsername: true},
			events:     nil,
			wantState:  ReviewerApproved,
		},
		{
			name:      "commented",
			events:    []DiscussionEvent{{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1}},
			wantState: ReviewerCommented,
		},
		{
			name: "re-review after comment → re-review requested",
			events: []DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1},
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT2},
			},
			wantState: ReviewerReReviewRequested,
		},
		{
			name: "comment after re-review → still commented",
			events: []DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT2},
			},
			wantState: ReviewerCommented,
		},
		{
			name:       "approved overrides comment",
			approvedBy: map[string]bool{testUsername: true},
			events:     []DiscussionEvent{{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1}},
			wantState:  ReviewerApproved,
		},
		{
			name:       "approved overrides re-review request",
			approvedBy: map[string]bool{testUsername: true},
			events:     []DiscussionEvent{{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1}},
			wantState:  ReviewerApproved,
		},
		{
			// KindApproval events carry the timestamp but state comes from approvedBy, not events.
			name:      "approval event alone does not change state (not in approvedBy)",
			events:    []DiscussionEvent{{AuthorUsername: testUsername, Kind: KindApproval, Timestamp: evT1}},
			wantState: ReviewerNotStarted,
		},
		{
			// GitLab's "requested review from @X" note fires on initial assignment
			// too, so a request with no prior comment must not read as a re-review.
			name: "re-review only, never commented → not started",
			events: []DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
			},
			wantState: ReviewerNotStarted,
		},
		{
			name:      "events from non-reviewer are ignored",
			events:    []DiscussionEvent{{AuthorUsername: testOther, Kind: KindComment, Timestamp: evT1}},
			wantState: ReviewerNotStarted,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			approvedBy := tc.approvedBy
			if approvedBy == nil {
				approvedBy = map[string]bool{}
			}
			result := DeriveReviewerInfos(singleReviewer(), tc.events, approvedBy, evT0)
			require.Len(t, result, 1, "want 1 reviewer")
			assert.Equal(t, tc.wantState, result[0].State, "want state")
		})
	}
}

func TestDeriveReviewerInfos_MultipleReviewers(t *testing.T) {
	reviewers := []ReviewerInfo{
		{Username: testUsername, Name: "Alice"},
		{Username: testOther, Name: "Bob"},
	}
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
		{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT2},
		{AuthorUsername: testOther, Kind: KindComment, Timestamp: evT1},
		{AuthorUsername: testOther, Kind: KindReviewRequest, Timestamp: evT3},
	}
	result := DeriveReviewerInfos(reviewers, events, nil, evT0)

	stateFor := func(username string) ReviewerState {
		for _, r := range result {
			if r.Username == username {
				return r.State
			}
		}
		require.Failf(t, "reviewer not found", "reviewer %q not found", username)
		return ReviewerNotStarted
	}

	assert.Equal(t, ReviewerCommented, stateFor(testUsername), testUsername)
	assert.Equal(t, ReviewerReReviewRequested, stateFor(testOther), testOther)
}

func TestDeriveReviewerInfos_WaitingSince_ReReviewRequested(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1},
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT2},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, evT2, result[0].WaitingSince, "WaitingSince should be re-review timestamp")
}

func TestDeriveReviewerInfos_WaitingSince_NotStarted_NoEvents(t *testing.T) {
	result := DeriveReviewerInfos(singleReviewer(), nil, nil, evT0)
	assert.Equal(t, evT0, result[0].WaitingSince, "WaitingSince should fall back to MR creation time")
}

func TestDeriveReviewerInfos_WaitingSince_NotStarted_AssignmentNote(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, evT1, result[0].WaitingSince, "WaitingSince should be the assignment note timestamp")
}

func TestDeriveReviewerInfos_WaitingSince_NotStarted_UsesLatestRequest(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT3},
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, evT3, result[0].WaitingSince)
}

func TestDeriveReviewerInfos_ReRequestAfterResolvedThread(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
		{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT2, Resolved: true},
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT3},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, ReviewerReReviewRequested, result[0].State)
	assert.Equal(t, evT3, result[0].WaitingSince)
}

func TestDeriveReviewerInfos_LostApprovalIsWaitedOnFromTheLoss(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
		{AuthorUsername: testUsername, Kind: KindApproval, Timestamp: evT2},
		{AuthorUsername: testUsername, Kind: KindApprovalRevoked, Timestamp: evT3},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, ReviewerNotStarted, result[0].State)
	assert.Equal(t, evT3, result[0].WaitingSince)
}

func TestDeriveReviewerInfos_WaitingSince_Commented(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)
	assert.Equal(t, evT1, result[0].WaitingSince, "WaitingSince should be comment timestamp")
}

func TestDeriveReviewerInfos_ApprovedAt_Set(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testUsername, Kind: KindApproval, Timestamp: evT2},
	}
	result := DeriveReviewerInfos(singleReviewer(), events, map[string]bool{testUsername: true}, evT0)
	assert.Equal(t, evT2, result[0].ApprovedAt, "ApprovedAt should be approval timestamp")
}

func TestDeriveReviewerInfos_Empty(t *testing.T) {
	result := DeriveReviewerInfos(nil, nil, nil, evT0)
	assert.Empty(t, result, "want empty result for no reviewers")
}

func TestCountRoundTrips(t *testing.T) {
	cases := []struct {
		name   string
		events []DiscussionEvent
		want   int
	}{
		{"nil events", nil, 0},
		{
			"no re-review events",
			[]DiscussionEvent{
				{Kind: KindComment},
				{Kind: KindApproval},
			},
			0,
		},
		{
			"a first request is not a round trip, however often repeated",
			[]DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT0},
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT2},
			},
			0,
		},
		{
			"each request after a review",
			[]DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT0, Resolved: true},
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT1},
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT2},
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT3},
			},
			2,
		},
		{
			"several people asked at once are one round trip",
			[]DiscussionEvent{
				{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT0},
				{AuthorUsername: testOther, Kind: KindComment, Timestamp: evT1},
				{AuthorUsername: testUsername, Kind: KindReviewRequest, Timestamp: evT2},
				{AuthorUsername: testOther, Kind: KindReviewRequest, Timestamp: evT2},
			},
			1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, CountRoundTrips(tc.events))
		})
	}
}

func TestApplyReportedStates(t *testing.T) {
	cases := []struct {
		name     string
		derived  ReviewerState
		reported ReviewerState
		want     ReviewerState
	}{
		{"reviewed without a comment note", ReviewerNotStarted, ReviewerCommented, ReviewerCommented},
		{"requested changes", ReviewerCommented, ReviewerRequestedChanges, ReviewerRequestedChanges},
		{"awaiting review after a review", ReviewerCommented, ReviewerNotStarted, ReviewerReReviewRequested},
		{"awaiting a first review", ReviewerNotStarted, ReviewerNotStarted, ReviewerNotStarted},
		{"re-requested stays re-requested", ReviewerReReviewRequested, ReviewerNotStarted, ReviewerReReviewRequested},
		{"approval set wins", ReviewerApproved, ReviewerCommented, ReviewerApproved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := []ReviewerInfo{{Username: testUsername, State: tc.derived, WaitingSince: evT1}}

			got := ApplyReportedStates(in, map[string]ReviewerState{testUsername: tc.reported})

			require.Len(t, got, 1)
			assert.Equal(t, tc.want, got[0].State)
			assert.Equal(t, evT1, got[0].WaitingSince, "the derivation keeps the timestamps")
		})
	}
}

func TestApplyReportedStates_UnreportedReviewerKeepsDerivedState(t *testing.T) {
	in := []ReviewerInfo{{Username: testUsername, State: ReviewerCommented}}

	got := ApplyReportedStates(in, map[string]ReviewerState{testOther: ReviewerRequestedChanges})

	assert.Equal(t, in, got)
}

func TestDeriveReviewerInfos_ResolvedCommentIsNotAStandingComment(t *testing.T) {
	events := []DiscussionEvent{{AuthorUsername: testUsername, Kind: KindComment, Timestamp: evT1, Resolved: true}}

	got := DeriveReviewerInfos(singleReviewer(), events, nil, evT0)

	require.Len(t, got, 1)
	assert.Equal(t, ReviewerNotStarted, got[0].State)
}

func TestDeriveParticipants(t *testing.T) {
	events := []DiscussionEvent{
		{AuthorUsername: testOther, Kind: KindComment, Timestamp: evT1, Resolved: true},
		{AuthorUsername: "carol", Kind: KindComment, Timestamp: evT1},
		{AuthorUsername: "dave", Kind: KindReviewRequest, Timestamp: evT1},
		{AuthorUsername: "erin", Kind: KindApproval, Timestamp: evT1},
		{AuthorUsername: testOther, Kind: KindComment, Timestamp: evT2},
	}
	approvedBy := map[string]bool{testUsername: true}

	got := DeriveParticipants(events, approvedBy)

	assert.Equal(t, []Participant{
		{Username: testUsername, Approved: true},
		{Username: testOther},
		{Username: "carol"},
		{Username: "erin"},
	}, got, "re-review targets are not participants; a revoked approval leaves erin unapproved")
}

func TestDeriveParticipants_None(t *testing.T) {
	assert.Nil(t, DeriveParticipants(nil, nil))
}
