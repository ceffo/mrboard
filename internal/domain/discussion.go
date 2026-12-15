package domain

import (
	"sort"
	"time"
)

// DiscussionEventKind classifies the action recorded in a DiscussionEvent.
type DiscussionEventKind int

const (
	// KindComment is a non-system note; AuthorUsername is who wrote it.
	KindComment DiscussionEventKind = iota
	// KindReviewRequest is a review request, first or repeated; AuthorUsername is the targeted reviewer.
	KindReviewRequest
	// KindApproval is the approval system note; AuthorUsername is the approving reviewer.
	KindApproval
	// KindReviewSubmitted is a review handed to the author without approving;
	// AuthorUsername is the reviewer.
	KindReviewSubmitted
	// KindApprovalRevoked is the loss of an approval, withdrawn or reset by a
	// push; AuthorUsername is the reviewer whose approval it was.
	KindApprovalRevoked
	// KindMarkedDraft is the MR becoming a draft; AuthorUsername is who toggled it.
	KindMarkedDraft
	// KindMarkedReady is the MR leaving draft; AuthorUsername is who toggled it.
	KindMarkedReady
)

// DiscussionEvent is a normalized, source-agnostic representation of a single
// action in a merge request discussion thread. REST and GQL responses each have
// an adapter that produces []DiscussionEvent; this package derives reviewer state
// from that stream without knowing the origin.
type DiscussionEvent struct {
	// AuthorUsername is who acted or who was targeted, per Kind.
	AuthorUsername string
	Timestamp      time.Time
	Kind           DiscussionEventKind
	// Resolved is true for a note in a resolved thread. It still counts as
	// participation, but no longer holds the MR in the author's court.
	Resolved bool
}

// isReview reports whether the event is its author looking at the MR.
func (e DiscussionEvent) isReview() bool {
	return e.Kind == KindComment || e.Kind == KindApproval || e.Kind == KindReviewSubmitted
}

// DeriveParticipants returns the users who commented or approved, in any thread,
// plus everyone in approvedBy, sorted by username.
// Approved reports whether the user is in approvedBy: an approval note whose
// approval was since revoked leaves a participant who has not approved.
func DeriveParticipants(events []DiscussionEvent, approvedBy map[string]bool) []Participant {
	seen := make(map[string]bool)
	for _, e := range events {
		if !e.isReview() || e.AuthorUsername == "" {
			continue
		}
		seen[e.AuthorUsername] = true
	}
	for u, ok := range approvedBy {
		if ok && u != "" {
			seen[u] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]Participant, 0, len(seen))
	for u := range seen {
		out = append(out, Participant{Username: u, Approved: approvedBy[u]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// DeriveReviewerInfos derives the full ReviewerInfo slice from a normalized event
// stream, the approved-by set, and the MR creation time.
// Only Username and Name are read from the input reviewers; State and the
// timestamps are computed and returned on the output slice.
func DeriveReviewerInfos(
	reviewers []ReviewerInfo,
	events []DiscussionEvent,
	approvedBy map[string]bool,
	mrCreatedAt time.Time,
) []ReviewerInfo {
	stamps := make(map[string]*reviewerStamps, len(reviewers))
	for _, r := range reviewers {
		stamps[r.Username] = &reviewerStamps{}
	}
	for _, e := range events {
		if s, ok := stamps[e.AuthorUsername]; ok {
			s.record(e)
		}
	}
	result := make([]ReviewerInfo, 0, len(reviewers))
	for _, r := range reviewers {
		s := stamps[r.Username]
		info := ReviewerInfo{
			Username:       r.Username,
			Name:           r.Name,
			State:          s.state(approvedBy[r.Username]),
			ReviewDueSince: later(s.lastRequest, s.lastRevocation),
			ReviewedAt:     s.lastReview,
		}
		if info.ReviewDueSince.IsZero() {
			info.ReviewDueSince = mrCreatedAt
		}
		if info.State == ReviewerApproved {
			info.ApprovedAt = s.lastApproval
		}
		info.WaitingSince = info.deriveWaitingSince()
		result = append(result, info)
	}
	return result
}

// reviewerStamps are the extremes of one reviewer's events.
type reviewerStamps struct {
	lastOpenComment time.Time // latest comment in a thread that is not resolved
	firstReview     time.Time // first review action of any kind, resolved threads included
	lastReview      time.Time // latest comment or submitted review, resolved threads included
	lastRequest     time.Time
	lastApproval    time.Time
	lastRevocation  time.Time
}

func (s *reviewerStamps) record(e DiscussionEvent) {
	if e.isReview() && (s.firstReview.IsZero() || e.Timestamp.Before(s.firstReview)) {
		s.firstReview = e.Timestamp
	}
	switch e.Kind {
	case KindComment:
		s.lastReview = later(s.lastReview, e.Timestamp)
		if !e.Resolved {
			s.lastOpenComment = later(s.lastOpenComment, e.Timestamp)
		}
	case KindReviewSubmitted:
		s.lastReview = later(s.lastReview, e.Timestamp)
	case KindReviewRequest:
		s.lastRequest = later(s.lastRequest, e.Timestamp)
	case KindApproval:
		s.lastApproval = later(s.lastApproval, e.Timestamp)
	case KindApprovalRevoked:
		s.lastRevocation = later(s.lastRevocation, e.Timestamp)
	}
}

// state classifies the reviewer from their events and the authoritative
// approved flag.
//
// The forge records a first assignment and a re-request identically, so a
// request is a re-review only for someone who had already reviewed. Their
// threads may be resolved by then: the author usually resolves them before
// asking again.
func (s *reviewerStamps) state(approved bool) ReviewerState {
	switch {
	case approved:
		return ReviewerApproved
	case !s.firstReview.IsZero() && s.lastRequest.After(s.firstReview) && s.lastRequest.After(s.lastOpenComment):
		return ReviewerReReviewRequested
	case !s.lastOpenComment.IsZero():
		return ReviewerCommented
	default:
		return ReviewerNotStarted
	}
}

// CountRoundTrips counts how many times the author handed the MR back: the
// review requests sent to at least one person who had already reviewed it.
// Requests made at the same instant are one hand-back.
func CountRoundTrips(events []DiscussionEvent) int {
	firstReview := make(map[string]time.Time)
	for _, e := range events {
		if !e.isReview() {
			continue
		}
		if at, ok := firstReview[e.AuthorUsername]; !ok || e.Timestamp.Before(at) {
			firstReview[e.AuthorUsername] = e.Timestamp
		}
	}
	handBacks := make(map[int64]bool)
	for _, e := range events {
		at, reviewed := firstReview[e.AuthorUsername]
		if e.Kind == KindReviewRequest && reviewed && e.Timestamp.After(at) {
			handBacks[e.Timestamp.UnixNano()] = true
		}
	}
	return len(handBacks)
}

// ApplyReportedStates overlays the review state the forge reports for each
// reviewer onto states derived from discussions. reported holds only the
// states the forge can express: NotStarted (awaiting review), Commented
// (reviewed) and RequestedChanges; a reviewer missing from it keeps the
// derived state. The approval set stays authoritative: an Approved reviewer is
// never overridden. A reviewer the forge reports as awaiting review after they
// had reviewed was asked to review again, so they become ReReviewRequested.
// Timestamps are left as they are: MergeRequest.DeriveTimes brings WaitingSince
// in line with the final state.
func ApplyReportedStates(reviewers []ReviewerInfo, reported map[string]ReviewerState) []ReviewerInfo {
	if len(reported) == 0 {
		return reviewers
	}
	out := make([]ReviewerInfo, len(reviewers))
	for i, r := range reviewers {
		if rs, ok := reported[r.Username]; ok && r.State != ReviewerApproved {
			r.State = reconcileReviewerState(r.State, rs)
		}
		out[i] = r
	}
	return out
}

func reconcileReviewerState(derived, reported ReviewerState) ReviewerState {
	switch reported {
	case ReviewerNotStarted:
		if derived == ReviewerNotStarted {
			return ReviewerNotStarted
		}
		return ReviewerReReviewRequested
	case ReviewerCommented, ReviewerRequestedChanges:
		return reported
	default:
		return derived
	}
}
