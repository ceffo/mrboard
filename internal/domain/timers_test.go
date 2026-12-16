package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeriveTimes_ReviewerWaitingSince(t *testing.T) {
	facts := ReviewerInfo{ReviewDueSince: evT1, ReviewedAt: evT0, ApproverSince: evT2, ApprovedAt: evT3}
	cases := []struct {
		name     string
		state    ReviewerState
		approver bool
		want     time.Time
	}{
		{"not started waits from the request", ReviewerNotStarted, false, evT1},
		{"not-started approver waits from the later promotion", ReviewerNotStarted, true, evT2},
		{"re-review waits from the request", ReviewerReReviewRequested, false, evT1},
		{"re-review of a later-promoted approver", ReviewerReReviewRequested, true, evT2},
		{"commented waits on the author from the review", ReviewerCommented, true, evT0},
		{"requested changes waits on the author from the review", ReviewerRequestedChanges, true, evT0},
		{"approved waits for nothing", ReviewerApproved, true, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := facts
			r.State, r.IsApprover = tc.state, tc.approver
			mr := MergeRequest{Phase: PhaseNeedsReview, Reviewers: []ReviewerInfo{r}}

			mr.DeriveTimes()

			assert.Equal(t, tc.want, mr.Reviewers[0].WaitingSince)
		})
	}
}

func TestDeriveTimes_ReRequestAfterPromotionRestartsTheTimer(t *testing.T) {
	mr := MergeRequest{Phase: PhaseNeedsReview, Reviewers: []ReviewerInfo{{
		State: ReviewerReReviewRequested, IsApprover: true, ApproverSince: evT1, ReviewDueSince: evT3,
	}}}

	mr.DeriveTimes()

	assert.Equal(t, evT3, mr.Reviewers[0].WaitingSince)
}

func TestTrackApprovers(t *testing.T) {
	now := evT3
	reviewer := func(approver bool, since time.Time) []ReviewerInfo {
		return []ReviewerInfo{{
			Username: testUsername, IsApprover: approver, ApproverSince: since, ReviewDueSince: evT1,
		}}
	}
	cases := []struct {
		name         string
		prev         MergeRequest
		approver     bool
		wantSince    time.Time
		wantsWaiting time.Time
	}{
		{"promoted since the last read", MergeRequest{Reviewers: reviewer(false, time.Time{})}, true, now, now},
		{
			"already an approver keeps the observed date",
			MergeRequest{Approvers: []string{testUsername}, Reviewers: reviewer(true, evT2)},
			true, evT2, evT2,
		},
		{
			"already an approver on the first read has no date",
			MergeRequest{Approvers: []string{testUsername}, Reviewers: reviewer(true, time.Time{})},
			true,
			time.Time{},
			evT1,
		},
		{
			"flagged an approver without being listed",
			MergeRequest{Reviewers: reviewer(true, time.Time{})},
			true,
			time.Time{},
			evT1,
		},
		{
			"an approver before being a reviewer waits from the request",
			MergeRequest{Approvers: []string{testUsername}},
			true,
			time.Time{},
			evT1,
		},
		{
			"no longer an approver",
			MergeRequest{Approvers: []string{testUsername}, Reviewers: reviewer(true, evT2)},
			false,
			time.Time{},
			evT1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mr := MergeRequest{Phase: PhaseNeedsReview, Reviewers: reviewer(tc.approver, time.Time{})}

			mr.TrackApprovers(tc.prev, now)

			assert.Equal(t, tc.wantSince, mr.Reviewers[0].ApproverSince)
			assert.Equal(t, tc.wantsWaiting, mr.Reviewers[0].WaitingSince)
		})
	}
}

func TestDraftTimes(t *testing.T) {
	draft, ready := DraftTimes([]DiscussionEvent{
		{Kind: KindMarkedReady, Timestamp: evT1},
		{Kind: KindMarkedDraft, Timestamp: evT2},
		{Kind: KindMarkedReady, Timestamp: evT3},
	}, evT0)
	assert.Equal(t, evT2, draft)
	assert.Equal(t, evT3, ready)

	draft, ready = DraftTimes(nil, evT0)
	assert.Equal(t, evT0, draft, "opened as a draft")
	assert.Equal(t, evT0, ready, "never a draft")
}

func TestDeriveTimes_ReadyToMergeSince(t *testing.T) {
	approved := func(approver bool, at time.Time) ReviewerInfo {
		return ReviewerInfo{State: ReviewerApproved, IsApprover: approver, ApprovedAt: at}
	}
	cases := []struct {
		name      string
		opened    time.Time
		reviewers []ReviewerInfo
		want      time.Time
	}{
		{
			"last approver, whatever basic reviewers add later", evT0,
			[]ReviewerInfo{approved(true, evT1), approved(true, evT2), approved(false, evT3)},
			evT2,
		},
		{"no approvers: the first approval", evT0, []ReviewerInfo{approved(false, evT3), approved(false, evT1)}, evT1},
		{"approved while a draft", evT2, []ReviewerInfo{approved(true, evT1)}, evT2},
		{"approval time unknown", evT0, []ReviewerInfo{approved(true, time.Time{})}, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mr := MergeRequest{Phase: PhaseReadyToMerge, NonDraftSince: tc.opened, Reviewers: tc.reviewers}

			mr.DeriveTimes()

			assert.Equal(t, tc.want, mr.ReadyToMergeSince)
		})
	}
}

func TestPhaseSince_EveryPhase(t *testing.T) {
	base := MergeRequest{CreatedAt: evT0}

	draft := base
	draft.Phase, draft.DraftSince = PhaseDraft, evT1
	assert.Equal(t, evT1, draft.PhaseSince())

	review := base
	review.Phase, review.NonDraftSince = PhaseNeedsReview, evT2
	review.DeriveTimes()
	assert.Equal(t, evT2, review.PhaseSince(), "review starts when the MR leaves draft")

	author := base
	author.Phase = PhaseNeedsAuthorAction
	author.Reviewers = []ReviewerInfo{{State: ReviewerCommented, ReviewedAt: evT3}}
	author.DeriveTimes()
	assert.Equal(t, evT3, author.PhaseSince())

	ready := base
	ready.Phase = PhaseReadyToMerge
	ready.Reviewers = []ReviewerInfo{{State: ReviewerApproved, IsApprover: true, ApprovedAt: evT2}}
	ready.DeriveTimes()
	require.Equal(t, evT2, ready.PhaseSince())

	ready.MergedAt = evT3
	assert.True(t, ready.PhaseSince().IsZero(), "a merged MR is in no phase")
}

func TestTrackApprovers_LedgerDate(t *testing.T) {
	dated := func(at time.Time) MergeRequest {
		return MergeRequest{Reviewers: []ReviewerInfo{{Username: testUsername, IsApprover: true, ApproverSince: at}}}
	}

	promoted := dated(evT1)
	promoted.TrackApprovers(MergeRequest{}, evT3)
	assert.Equal(t, evT1, promoted.Reviewers[0].ApproverSince, "the ledger beats the time of this read")

	again := dated(evT1)
	again.TrackApprovers(dated(evT2), evT3)
	assert.Equal(t, evT2, again.Reviewers[0].ApproverSince, "a later observation is a promotion the ledger missed")
}

func TestDeriveTimes_ReviewWaitsOnlyWhileOpen(t *testing.T) {
	requested := []ReviewerInfo{
		{State: ReviewerNotStarted, IsApprover: true, ReviewDueSince: evT1},
		{State: ReviewerCommented, ReviewedAt: evT1},
	}

	open := MergeRequest{Phase: PhaseNeedsAuthorAction, NonDraftSince: evT2, Reviewers: slices.Clone(requested)}
	open.DeriveTimes()
	assert.Equal(t, evT2, open.Reviewers[0].WaitingSince, "asked while a draft, waited on since it opened")
	assert.Equal(t, evT1, open.Reviewers[1].WaitingSince)

	draft := MergeRequest{Phase: PhaseDraft, DraftSince: evT2, Reviewers: slices.Clone(requested)}
	draft.DeriveTimes()
	assert.True(t, draft.Reviewers[0].WaitingSince.IsZero(), "nobody owes a review of a draft")
}

func TestOpenSince(t *testing.T) {
	assert.Equal(t, evT0, MergeRequest{CreatedAt: evT0}.OpenSince())
	assert.Equal(t, evT1, MergeRequest{CreatedAt: evT0, DraftSince: evT1}.OpenSince())
	assert.Equal(t, evT2, MergeRequest{CreatedAt: evT0, NonDraftSince: evT2}.OpenSince())
}
