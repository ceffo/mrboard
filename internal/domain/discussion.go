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
	// KindReReviewRequest is a re-review system note; AuthorUsername is the targeted reviewer.
	KindReReviewRequest
	// KindApproval is the approval system note; AuthorUsername is the approving reviewer.
	KindApproval
)

// DiscussionEvent is a normalized, source-agnostic representation of a single
// action in a merge request discussion thread. REST and GQL responses each have
// an adapter that produces []DiscussionEvent; this package derives reviewer state
// from that stream without knowing the origin.
type DiscussionEvent struct {
	// AuthorUsername is who acted (KindComment/KindApproval) or who was targeted (KindReReviewRequest).
	AuthorUsername string
	Timestamp      time.Time
	Kind           DiscussionEventKind
	// Resolved is true for a note in a resolved thread. It still counts as
	// participation, but no longer holds the MR in the author's court.
	Resolved bool
}

// DeriveParticipants returns the users who commented or approved, in any thread,
// plus everyone in approvedBy, sorted by username.
// Approved reports whether the user is in approvedBy: an approval note whose
// approval was since revoked leaves a participant who has not approved.
func DeriveParticipants(events []DiscussionEvent, approvedBy map[string]bool) []Participant {
	seen := make(map[string]bool)
	for _, e := range events {
		if e.Kind == KindReReviewRequest || e.AuthorUsername == "" {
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
// Only Username and Name are read from the input reviewers; State, WaitingSince,
// and ApprovedAt are computed and returned on the output slice.
func DeriveReviewerInfos(
	reviewers []ReviewerInfo,
	events []DiscussionEvent,
	approvedBy map[string]bool,
	mrCreatedAt time.Time,
) []ReviewerInfo {
	type timestamps struct {
		lastComment        time.Time
		firstReviewRequest time.Time // earliest "requested review" note — proxy for when the reviewer was assigned
		lastReviewRequest  time.Time // latest "requested review" note — when a re-review was last asked for
		lastApproval       time.Time
	}
	stamps := make(map[string]*timestamps, len(reviewers))
	for _, r := range reviewers {
		stamps[r.Username] = &timestamps{}
	}
	for _, e := range events {
		s, ok := stamps[e.AuthorUsername]
		if !ok || e.Resolved {
			continue
		}
		switch e.Kind {
		case KindComment:
			if e.Timestamp.After(s.lastComment) {
				s.lastComment = e.Timestamp
			}
		case KindReReviewRequest:
			if s.firstReviewRequest.IsZero() || e.Timestamp.Before(s.firstReviewRequest) {
				s.firstReviewRequest = e.Timestamp
			}
			if e.Timestamp.After(s.lastReviewRequest) {
				s.lastReviewRequest = e.Timestamp
			}
		case KindApproval:
			if e.Timestamp.After(s.lastApproval) {
				s.lastApproval = e.Timestamp
			}
		}
	}
	result := make([]ReviewerInfo, 0, len(reviewers))
	for _, r := range reviewers {
		s := stamps[r.Username]
		state := deriveReviewerState(approvedBy[r.Username], s.lastComment, s.lastReviewRequest)
		var waitingSince, approvedAt time.Time
		switch state {
		case ReviewerNotStarted:
			waitingSince = s.firstReviewRequest
			if waitingSince.IsZero() {
				waitingSince = mrCreatedAt
			}
		case ReviewerReReviewRequested:
			waitingSince = s.lastReviewRequest
			if waitingSince.IsZero() {
				waitingSince = mrCreatedAt
			}
		case ReviewerCommented:
			waitingSince = s.lastComment
		}
		if state == ReviewerApproved {
			approvedAt = s.lastApproval
		}
		result = append(result, ReviewerInfo{
			Username:     r.Username,
			Name:         r.Name,
			State:        state,
			WaitingSince: waitingSince,
			ApprovedAt:   approvedAt,
		})
	}
	return result
}

// CountRoundTrips counts KindReReviewRequest events, which corresponds to how
// many times the MR bounced between reviewer and author.
func CountRoundTrips(events []DiscussionEvent) int {
	count := 0
	for _, e := range events {
		if e.Kind == KindReReviewRequest && !e.Resolved {
			count++
		}
	}
	return count
}

// deriveReviewerState classifies a single reviewer's state from their timestamp
// extremes and the authoritative approved flag.
//
// GitLab emits the same "requested review from @X" system note both when a
// reviewer is first assigned and when the author genuinely re-requests review.
// A re-review request only counts once the reviewer has actually commented —
// otherwise a freshly assigned reviewer would be misclassified as waiting to
// re-review something they never looked at.
func deriveReviewerState(approved bool, lastComment, lastReReview time.Time) ReviewerState {
	if approved {
		return ReviewerApproved
	}
	if lastComment.IsZero() {
		return ReviewerNotStarted
	}
	if !lastReReview.IsZero() && lastReReview.After(lastComment) {
		return ReviewerReReviewRequested
	}
	return ReviewerCommented
}

// ApplyReportedStates overlays the review state the forge reports for each
// reviewer onto states derived from discussions. reported holds only the
// states the forge can express: NotStarted (awaiting review), Commented
// (reviewed) and RequestedChanges; a reviewer missing from it keeps the
// derived state. The approval set stays authoritative: an Approved reviewer is
// never overridden. A reviewer the forge reports as awaiting review after they
// had reviewed was asked to review again, so they become ReReviewRequested.
// WaitingSince and ApprovedAt are kept from the derivation.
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
