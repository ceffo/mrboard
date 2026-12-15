package domain

import (
	"slices"
	"time"
)

// The rules in this file are specified in docs/adr/0021-phase-and-reviewer-timers.md.

// DraftTimes returns when the MR last became a draft and when it last left
// draft, each falling back to createdAt when no toggle was recorded. Only the
// one matching the MR's current draft flag is meaningful.
func DraftTimes(events []DiscussionEvent, createdAt time.Time) (draftSince, nonDraftSince time.Time) {
	draftSince, nonDraftSince = createdAt, createdAt
	for _, e := range events {
		switch e.Kind {
		case KindMarkedDraft:
			draftSince = later(draftSince, e.Timestamp)
		case KindMarkedReady:
			nonDraftSince = later(nonDraftSince, e.Timestamp)
		}
	}
	return draftSince, nonDraftSince
}

// SetDraftTimes records the toggle time matching draft and clears the other.
func (mr *MergeRequest) SetDraftTimes(draft bool, draftSince, nonDraftSince time.Time) {
	mr.DraftSince, mr.NonDraftSince = time.Time{}, time.Time{}
	if draft {
		mr.DraftSince = draftSince
	} else {
		mr.NonDraftSince = nonDraftSince
	}
}

// DeriveTimes recomputes every reviewer's WaitingSince, then the MR's
// WaitingSince and ReadyToMergeSince, from the recorded facts. Call it once
// Phase, the reviewers' states and their approver flags are final.
func (mr *MergeRequest) DeriveTimes() {
	opened := mr.OpenSince()
	for i := range mr.Reviewers {
		r := &mr.Reviewers[i]
		r.WaitingSince = r.deriveWaitingSince()
		if !r.owesReview() {
			continue
		}
		if mr.Phase == PhaseDraft {
			r.WaitingSince = time.Time{}
		} else {
			r.WaitingSince = later(r.WaitingSince, opened)
		}
	}
	mr.WaitingSince = DeriveWaitingSince(mr.Phase, mr.Reviewers, opened)
	mr.ReadyToMergeSince = time.Time{}
	if mr.Phase == PhaseReadyToMerge {
		mr.ReadyToMergeSince = deriveReadyToMergeSince(mr.Reviewers, opened)
	}
}

// TrackApprovers dates each reviewer's approver status by comparing the MR with
// prev, the last-known copy of it. A date already on the reviewer comes from the
// approver ledger (ApproversSince) and is kept unless prev holds a later one.
// Without it, someone who was already an approver keeps prev's date and someone
// who was not became one at now: no forge event records the change, so the date
// is when it was first observed. It re-derives the times.
func (mr *MergeRequest) TrackApprovers(prev MergeRequest, now time.Time) {
	was := make(map[string]ReviewerInfo, len(prev.Reviewers))
	for _, r := range prev.Reviewers {
		was[r.Username] = r
	}
	for i := range mr.Reviewers {
		r := &mr.Reviewers[i]
		switch {
		case !r.IsApprover:
			r.ApproverSince = time.Time{}
		case was[r.Username].IsApprover || slices.Contains(prev.Approvers, r.Username):
			r.ApproverSince = later(r.ApproverSince, was[r.Username].ApproverSince)
		case r.ApproverSince.IsZero():
			r.ApproverSince = now
		}
	}
	mr.DeriveTimes()
}

// PhaseSince returns when the MR entered its current phase. It is zero for a
// merged MR, and for a ready one whose approval times are unknown.
func (mr MergeRequest) PhaseSince() time.Time {
	switch {
	case mr.Merged():
		return time.Time{}
	case mr.Phase == PhaseDraft:
		return mr.OpenSince()
	case mr.Phase == PhaseReadyToMerge:
		return mr.ReadyToMergeSince
	default:
		return mr.WaitingSince
	}
}

// OpenSince returns when the MR last became a draft or last left draft,
// whichever it is now; its creation when it was never toggled.
func (mr MergeRequest) OpenSince() time.Time {
	switch {
	case !mr.NonDraftSince.IsZero():
		return mr.NonDraftSince
	case !mr.DraftSince.IsZero():
		return mr.DraftSince
	default:
		return mr.CreatedAt
	}
}

// owesReview reports whether the reviewer is the one being waited on.
func (r ReviewerInfo) owesReview() bool {
	return r.State == ReviewerNotStarted || r.State == ReviewerReReviewRequested
}

// deriveWaitingSince returns when the reviewer's current state began: since
// they last reviewed while the author has the ball, since the review last
// became theirs, as a reviewer or as an approver, while they have it.
func (r ReviewerInfo) deriveWaitingSince() time.Time {
	switch {
	case r.owesReview() && r.IsApprover:
		return later(r.ReviewDueSince, r.ApproverSince)
	case r.owesReview():
		return r.ReviewDueSince
	case r.WaitsOnAuthor():
		return r.ReviewedAt
	default:
		return time.Time{}
	}
}

// deriveReadyToMergeSince returns when the approvals that made the MR ready
// were complete: the last designated approver's approval, or, with none
// designated, the first approval. An MR cannot be ready before openedAt.
func deriveReadyToMergeSince(reviewers []ReviewerInfo, openedAt time.Time) time.Time {
	var lastApprover, first time.Time
	hasApprovers := false
	for _, r := range reviewers {
		hasApprovers = hasApprovers || r.IsApprover
		if r.State != ReviewerApproved || r.ApprovedAt.IsZero() {
			continue
		}
		if r.IsApprover {
			lastApprover = later(lastApprover, r.ApprovedAt)
		}
		if first.IsZero() || r.ApprovedAt.Before(first) {
			first = r.ApprovedAt
		}
	}
	since := first
	if hasApprovers {
		since = lastApprover
	}
	if since.IsZero() {
		return since
	}
	return later(since, openedAt)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
