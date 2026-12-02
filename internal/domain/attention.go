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

// Lane values, in board order. The first three and the last follow the user's
// own MRs; Reviewing holds everyone else's MRs the user reviews. The values are
// the keys of state.yaml's filter.lanes, so a lane keeps its number: add new
// lanes at the end and never renumber.
const (
	LaneWorking           Lane = iota // the user's own MR: draft, or no reviewers yet
	LaneRework                        // the user's own MR: a reviewer commented or requested changes
	LaneWaitingForReviews             // the user's own MR waits on its reviewers
	LaneReviewing                     // someone else's MR the user reviews and has not approved
	LaneApproved                      // the user's MR is approved, or the user approved
)

// Lanes lists every lane in board order.
var Lanes = []Lane{LaneWorking, LaneRework, LaneWaitingForReviews, LaneReviewing, LaneApproved}

// String returns the snake_case name used in JSON output and logs.
func (l Lane) String() string {
	switch l {
	case LaneWorking:
		return "working"
	case LaneRework:
		return "rework"
	case LaneWaitingForReviews:
		return "waiting_for_reviews"
	case LaneReviewing:
		return "reviewing"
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
	switch {
	case mr.Phase == PhaseDraft:
		return LaneWorking
	case mr.Phase == PhaseReadyToMerge:
		return LaneApproved
	case len(mr.Reviewers) == 0:
		return LaneWorking
	case mr.Phase == PhaseNeedsAuthorAction:
		return LaneRework
	default:
		return LaneWaitingForReviews
	}
}

func (mr MergeRequest) reviewerLane(username string) Lane {
	if r := mr.reviewerEntry(username); r != nil && r.State == ReviewerApproved {
		return LaneApproved
	}
	if p := mr.participant(username); p != nil && p.Approved {
		return LaneApproved
	}
	return LaneReviewing
}

// AwaitsReviewFrom reports whether the next move on a non-draft MR is
// username's review: they have not started and are a required reviewer
// (RequiresReviewBy), or the author asked them to review again.
func (mr MergeRequest) AwaitsReviewFrom(username string) bool {
	r := mr.reviewerEntry(username)
	if r == nil || mr.Phase == PhaseDraft || mr.owns(username) {
		return false
	}
	switch r.State {
	case ReviewerReReviewRequested:
		return true
	case ReviewerNotStarted:
		return mr.RequiresReviewBy(username)
	default:
		return false
	}
}

// NeedsAttention reports whether the ball is in username's court: their review
// is awaited (AwaitsReviewFrom), or their own MR sits in Rework or Approved.
func (mr MergeRequest) NeedsAttention(username string) bool {
	lane, ok := mr.LaneFor(username)
	if !ok {
		return false
	}
	if mr.owns(username) {
		return lane == LaneRework || lane == LaneApproved
	}
	return mr.AwaitsReviewFrom(username)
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
