package domain

// Role is how a user is connected to a merge request.
type Role string

// Role values.
const (
	RoleAuthor      Role = "author"
	RoleAssignee    Role = "assignee"
	RoleReviewer    Role = "reviewer"
	RoleParticipant Role = "participant"
)

// RolesOf returns every way username is connected to the MR, in the fixed order
// author, assignee, reviewer, participant. A reviewer is anyone in the reviewer
// list, required or not; a participant is anyone in Participants. An empty
// username has no roles.
func (mr MergeRequest) RolesOf(username string) []Role {
	if username == "" {
		return nil
	}
	var roles []Role
	if mr.Author == username {
		roles = append(roles, RoleAuthor)
	}
	if mr.Assignee == username {
		roles = append(roles, RoleAssignee)
	}
	if mr.reviewerEntry(username) != nil {
		roles = append(roles, RoleReviewer)
	}
	if mr.participant(username) != nil {
		roles = append(roles, RoleParticipant)
	}
	return roles
}

// Lane is where an MR sits on the board as one user sees it (docs/adr/0017).
// Unlike MRPhase, which belongs to the MR, a lane is relative to a user.
type Lane int

// Lane values, in board order.
const (
	LaneWorking           Lane = iota // the user's own MR: draft, unreviewed, or rework asked
	LaneNeedsReview                   // the user owes a review
	LaneWaitingForReviews             // the user's own MR waits on its reviewers
	LaneWaitingOnAuthor               // the user reviewed; the ball is with the author
	LaneApproved                      // the user's MR is approved, or the user approved
)

// Lanes lists every lane in board order.
var Lanes = []Lane{LaneWorking, LaneNeedsReview, LaneWaitingForReviews, LaneWaitingOnAuthor, LaneApproved}

// String returns the snake_case name used in JSON output and logs.
func (l Lane) String() string {
	switch l {
	case LaneWorking:
		return "working"
	case LaneNeedsReview:
		return "needs_review"
	case LaneWaitingForReviews:
		return "waiting_for_reviews"
	case LaneWaitingOnAuthor:
		return "waiting_on_author"
	case LaneApproved:
		return "approved"
	default:
		return unknownName
	}
}

// Concerns reports whether the MR belongs in username's point of view: they are
// its author or assignee, a required reviewer (RequiresReviewBy), or a
// participant. An optional reviewer who never took part is not concerned. An
// empty username is concerned by nothing.
func (mr MergeRequest) Concerns(username string) bool {
	if username == "" {
		return false
	}
	return mr.owns(username) || mr.RequiresReviewBy(username) || mr.participated(username)
}

// RequiresReviewBy reports whether username is a required reviewer: a reviewer
// who is a required approver (IsApprover), or the MR's sole reviewer.
func (mr MergeRequest) RequiresReviewBy(username string) bool {
	r := mr.reviewerEntry(username)
	return r != nil && (r.IsApprover || len(mr.Reviewers) == 1)
}

// LaneFor returns the lane the MR sits in from username's point of view, and
// false when it does not concern them. The owner's placement (author or
// assignee) wins over a reviewer's.
func (mr MergeRequest) LaneFor(username string) (Lane, bool) {
	if !mr.Concerns(username) {
		return 0, false
	}
	if mr.owns(username) {
		return mr.ownerLane(), true
	}
	return mr.reviewerLane(username), true
}

func (mr MergeRequest) ownerLane() Lane {
	switch mr.Phase {
	case PhaseReadyToMerge:
		return LaneApproved
	case PhaseNeedsReview:
		if len(mr.Reviewers) > 0 {
			return LaneWaitingForReviews
		}
	}
	return LaneWorking
}

func (mr MergeRequest) reviewerLane(username string) Lane {
	r := mr.reviewerEntry(username)
	if r == nil {
		if p := mr.participant(username); p != nil && p.Approved {
			return LaneApproved
		}
		return LaneWaitingOnAuthor
	}
	if r.State == ReviewerApproved {
		return LaneApproved
	}
	if mr.Phase == PhaseDraft {
		return LaneWaitingOnAuthor
	}
	switch r.State {
	case ReviewerReReviewRequested:
		return LaneNeedsReview
	case ReviewerNotStarted:
		if mr.RequiresReviewBy(username) {
			return LaneNeedsReview
		}
	}
	return LaneWaitingOnAuthor
}

// NeedsAttention reports whether the ball is in username's court: they owe a
// review (LaneNeedsReview), or they own the MR and reviewers handed it back
// (PhaseNeedsAuthorAction) or approved it (PhaseReadyToMerge).
func (mr MergeRequest) NeedsAttention(username string) bool {
	lane, ok := mr.LaneFor(username)
	if !ok {
		return false
	}
	if lane == LaneNeedsReview {
		return true
	}
	return mr.owns(username) && (mr.Phase == PhaseNeedsAuthorAction || mr.Phase == PhaseReadyToMerge)
}

func (mr MergeRequest) owns(username string) bool {
	return username != "" && (mr.Author == username || mr.Assignee == username)
}

func (mr MergeRequest) participated(username string) bool {
	if mr.participant(username) != nil {
		return true
	}
	r := mr.reviewerEntry(username)
	return r != nil && r.State != ReviewerNotStarted
}

// reviewerEntry returns username's reviewer entry, or nil when they have none.
func (mr MergeRequest) reviewerEntry(username string) *ReviewerInfo {
	if username == "" {
		return nil
	}
	for i := range mr.Reviewers {
		if mr.Reviewers[i].Username == username {
			return &mr.Reviewers[i]
		}
	}
	return nil
}

func (mr MergeRequest) participant(username string) *Participant {
	if username == "" {
		return nil
	}
	for i := range mr.Participants {
		if mr.Participants[i].Username == username {
			return &mr.Participants[i]
		}
	}
	return nil
}

// NeedsReviewBy reports whether username is expected to review the MR: it is
// open (not merged), not a draft, and username has a reviewer entry on it that
// is an approver who has not approved yet, or whose state is Commented,
// RequestedChanges or ReReviewRequested. Only the MR's reviewer list counts: an approval-rule
// approver who is not a reviewer on the MR is not asked to review it.
//
// Unlike LaneFor, this rule measures workload (docs/adr/0015): a reviewer who
// commented or requested changes still owes a review, and one who has not
// started owes it only as an approver. An empty username never needs to review.
func (mr MergeRequest) NeedsReviewBy(username string) bool {
	if username == "" || mr.Phase == PhaseDraft || mr.Merged() {
		return false
	}
	for _, r := range mr.Reviewers {
		if r.Username != username {
			continue
		}
		if r.IsApprover && r.State != ReviewerApproved {
			return true
		}
		return r.WaitsOnAuthor() || r.State == ReviewerReReviewRequested
	}
	return false
}
