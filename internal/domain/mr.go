// Package domain defines the core types and business logic for mrboard.
package domain

import (
	"fmt"
	"time"
)

const (
	minutesPerHour = 60
	hoursPerDay    = 24
	daysPerMonth   = 30
	monthsPerYear  = 12
)

// DiscussionNote is a single note within a discussion thread.
type DiscussionNote struct {
	Author    string
	Body      string
	CreatedAt time.Time
	System    bool
}

// Thread is a collapsible discussion thread on an MR.
type Thread struct {
	Notes    []DiscussionNote
	Resolved bool
}

// ReviewerState tracks where a reviewer is in the review lifecycle.
type ReviewerState int

// Reviewer lifecycle states, in rough progression.
const (
	ReviewerNotStarted        ReviewerState = iota // assigned, no activity
	ReviewerCommented                              // left comments; ball is in author's court
	ReviewerReReviewRequested                      // author re-requested; ball in reviewer's court
	ReviewerApproved                               // approved (terminal unless revoked)
	// ReviewerRequestedChanges: submitted a review asking for changes; ball is in
	// author's court until the author re-requests review or the reviewer approves.
	ReviewerRequestedChanges
)

// MRPhase classifies the overall state of a merge request.
type MRPhase int

// MR phase values, in priority order per domain-model.md.
const (
	PhaseDraft             MRPhase = iota // MR is still a draft
	PhaseNeedsReview                      // ball is in reviewer(s)' court
	PhaseNeedsAuthorAction                // ball is in author's court
	PhaseReadyToMerge                     // all threads resolved + enough approvals
)

// unknownName is the String of a value outside its enum.
const unknownName = "unknown"

// String returns the snake_case name used in JSON output and logs.
func (s ReviewerState) String() string {
	switch s {
	case ReviewerNotStarted:
		return "not_started"
	case ReviewerCommented:
		return "commented"
	case ReviewerReReviewRequested:
		return "re_review_requested"
	case ReviewerApproved:
		return "approved"
	case ReviewerRequestedChanges:
		return "requested_changes"
	default:
		return unknownName
	}
}

// String returns the snake_case name used in JSON output and logs.
func (p MRPhase) String() string {
	switch p {
	case PhaseDraft:
		return "draft"
	case PhaseNeedsReview:
		return "needs_review"
	case PhaseNeedsAuthorAction:
		return "needs_author_action"
	case PhaseReadyToMerge:
		return "ready_to_merge"
	default:
		return unknownName
	}
}

// User is a GitLab instance user, used for username-to-ID resolution.
// Distinct from ProjectMember: a User is resolved instance-wide from a username,
// while ProjectMember is project-scoped membership.
type User struct {
	ID       int64
	Username string
	Name     string
}

// ProjectMember is a GitLab project member.
type ProjectMember struct {
	UserID   int64
	Username string
	Name     string
}

// ReviewerInfo holds the current state for a single reviewer on an MR.
type ReviewerInfo struct {
	Username     string
	Name         string
	State        ReviewerState
	WaitingSince time.Time // when State began, derived from the facts below (MergeRequest.DeriveTimes)
	ApprovedAt   time.Time // zero unless State == ReviewerApproved
	IsApprover   bool      // a required approver of the MR (MergeRequest.Approvers)

	// ReviewDueSince is when the review last became theirs to do: their latest
	// review request, or the later loss of their approval; the MR's creation
	// when neither was recorded.
	ReviewDueSince time.Time
	// ReviewedAt is their latest comment or submitted review; zero when none.
	ReviewedAt time.Time
	// ApproverSince is when they became an approver, from the approver ledger
	// (ApproversSince) or else from comparing reads (MergeRequest.TrackApprovers);
	// zero when neither saw it happen.
	ApproverSince time.Time
}

// WaitsOnAuthor reports whether the reviewer handed the ball to the author:
// they commented or requested changes.
func (r ReviewerInfo) WaitsOnAuthor() bool {
	return r.State == ReviewerCommented || r.State == ReviewerRequestedChanges
}

// Participant is a user who took part in an MR's review.
type Participant struct {
	Username string
	Approved bool // their approval currently stands
}

// FileDiff holds the diff for a single file in an MR.
type FileDiff struct {
	OldPath      string
	NewPath      string
	NewFile      bool
	DeletedFile  bool
	RenamedFile  bool
	TooLarge     bool
	Diff         string // raw unified diff text
	LinesAdded   int
	LinesRemoved int
}

// MRDiff holds diff refs and per-file diffs for a single MR.
type MRDiff struct {
	BaseSHA string
	HeadSHA string
	Files   []FileDiff
}

// MRKey uniquely identifies a merge request across all sources, independent of
// position in any slice or column. It is the single identity type for selection
// tracking, dedup, and cache lookups — see docs/adr/0005.
type MRKey struct {
	ProjectID int
	IID       int
}

// Key returns mr's identity for selection tracking, dedup, and cache lookups.
func (mr MergeRequest) Key() MRKey {
	return MRKey{ProjectID: mr.ProjectID, IID: mr.IID}
}

// MergeRequest is the core domain type representing a GitLab merge request.
type MergeRequest struct {
	ID           int
	IID          int
	ProjectID    int
	Title        string
	Author       string // GitLab username — canonical ID
	AuthorName   string // display name; falls back to Author if empty
	Assignee     string // GitLab username of the current assignee
	AssigneeName string // display name; falls back to Assignee if empty
	WebURL       string
	ProjectPath  string // namespace/project without domain, e.g. "group/repo"
	Description  string

	Phase               MRPhase
	DetailedMergeStatus string // raw value from GitLab's detailed_merge_status field
	SourceBranch        string // raw value from GitLab's source_branch field
	TargetBranch        string // raw value from GitLab's target_branch field
	Reviewers           []ReviewerInfo

	// Approvers are the MR's required approvers: the members of every
	// approval rule that requires every member (ApproverRule.RequiredMembers),
	// regardless of whether they are currently assigned as a reviewer on this
	// MR. Distinct from ReviewerInfo.IsApprover, which only flags entries
	// already present in Reviewers.
	Approvers []string
	// ApproverRules are the approval rules Approvers is derived from, one entry
	// per rule. At most one is Managed: the rule mrboard writes. Nil on an MR
	// read from a snapshot written before rules were recorded.
	ApproverRules []ApproverRule

	CreatedAt         time.Time
	UpdatedAt         time.Time // GitLab's updated_at; bumped on notes, approvals, reviewer changes, title/draft edits
	DraftSince        time.Time // when it last became a draft; zero unless it is one
	NonDraftSince     time.Time // when it last left draft, or CreatedAt; zero for a draft
	WaitingSince      time.Time // see DeriveWaitingSince
	ReadyToMergeSince time.Time // zero unless Phase == PhaseReadyToMerge

	OpenThreads    int
	RoundTripCount int

	ReviewerSource bool // true when this MR came only from a reviewer-source fetch

	// Participants are the users who commented on, approved or requested changes
	// to the MR, reviewers or not, sorted by username (DeriveParticipants).
	Participants []Participant

	IssueType string // populated asynchronously; "" means not yet fetched or no linked ticket

	// HeadSHA is the commit at the head of the MR's diff. A push moves it; comments,
	// labels and approvals do not. DiffStats describe the diff at this SHA.
	HeadSHA string
	// DiffStats are the per-file line counts of the MR's diff at HeadSHA. Nil means
	// unknown (never fetched, or the fetch for this HeadSHA failed); an empty non-nil
	// slice is a known empty diff. Review size is derived from them at read time.
	DiffStats []FileDiffStat
	// GeneratedRules are the generated-file markings of the root .gitattributes on the
	// MR's target branch, or at HeadSHA when the MR's diff changes that file, in file
	// order. Nil means none (no file, no markings, or not read). They feed
	// NewSizeExclusions, so they apply at read time like the stats.
	GeneratedRules []GeneratedRule
	// GeneratedRulesUnknown is true when the .gitattributes read failed and no earlier
	// rules exist for the MR: its review size is then unknown, never one that counts
	// files the repository may mark generated.
	GeneratedRulesUnknown bool

	// MergedAt is when the MR was merged; zero for an open MR. Closed-unmerged MRs are
	// never listed, so a listed MR with a zero MergedAt is open.
	MergedAt time.Time
}

// Merged reports whether mr has been merged.
func (mr MergeRequest) Merged() bool {
	return !mr.MergedAt.IsZero()
}

// MeasureReviewSize computes mr's review size from its diff stats under e.
// The size is unknown while the MR's generated-file rules are unknown.
func (mr MergeRequest) MeasureReviewSize(e SizeExclusions) SizeMeasurement {
	if mr.GeneratedRulesUnknown {
		return SizeMeasurement{Size: UnknownReviewSize}
	}
	return e.MeasureReviewSize(mr.DiffStats)
}

// AuthorUsername returns the current assignee's username, or the MR opener's when unassigned.
func (mr MergeRequest) AuthorUsername() string {
	if mr.Assignee != "" {
		return mr.Assignee
	}
	return mr.Author
}

// DisplayAuthor returns the human-readable name of the MR opener, falling back to the username.
func (mr MergeRequest) DisplayAuthor() string {
	if mr.AuthorName != "" {
		return mr.AuthorName
	}
	return mr.Author
}

// DisplayAssignee returns the human-readable assignee name, falling back to the
// assignee username, and then to DisplayAuthor when no assignee is set.
func (mr MergeRequest) DisplayAssignee() string {
	if mr.Assignee != "" {
		if mr.AssigneeName != "" {
			return mr.AssigneeName
		}
		return mr.AuthorUsername()
	}
	return mr.DisplayAuthor()
}

// ClassifyPhase determines the MRPhase from the MR's fields.
// Evaluated in priority order per docs/domain-model.md.
// mergeable is kept for caller compatibility but no longer drives phase assignment.
// The "Approved" column (PhaseReadyToMerge) is entered when all IsApprover reviewers
// have approved. With no designated approvers, the team still waits for one
// approval: one approving reviewer, and none whose comments wait on the author.
func ClassifyPhase(draft bool, _ bool, reviewers []ReviewerInfo) MRPhase {
	if draft {
		return PhaseDraft
	}
	approverCount, approvedCount := 0, 0
	for _, r := range reviewers {
		if r.IsApprover {
			approverCount++
			if r.State == ReviewerApproved {
				approvedCount++
			}
		}
	}
	for _, r := range reviewers {
		if r.State == ReviewerRequestedChanges {
			return PhaseNeedsAuthorAction
		}
	}
	if approverCount > 0 && approvedCount == approverCount {
		return PhaseReadyToMerge
	}
	anyApproved := false
	for _, r := range reviewers {
		if r.State == ReviewerCommented {
			return PhaseNeedsAuthorAction
		}
		anyApproved = anyApproved || r.State == ReviewerApproved
	}
	if approverCount == 0 && anyApproved {
		return PhaseReadyToMerge
	}
	return PhaseNeedsReview
}

// DeriveWaitingSince computes MergeRequest.WaitingSince for a given phase, per
// docs/domain-model.md: NeedsAuthorAction tracks the latest reviewer comment;
// NeedsReview tracks the latest re-review request, falling back to openedAt,
// when the MR became reviewable. Other phases have no WaitingSince.
func DeriveWaitingSince(phase MRPhase, reviewers []ReviewerInfo, openedAt time.Time) time.Time {
	switch phase {
	case PhaseNeedsAuthorAction:
		var since time.Time
		for _, r := range reviewers {
			if r.WaitsOnAuthor() && r.WaitingSince.After(since) {
				since = r.WaitingSince
			}
		}
		return since
	case PhaseNeedsReview:
		since := openedAt
		for _, r := range reviewers {
			if r.State == ReviewerReReviewRequested && r.WaitingSince.After(since) {
				since = r.WaitingSince
			}
		}
		return since
	default:
		return time.Time{}
	}
}

// FormatDuration formats a duration as a human-readable string.
// Units: < 1m, Xm, Xh Ym, Xd Yh, Xmo Yd, Xy Xmo.
func FormatDuration(d time.Duration) string {
	if d < time.Minute {
		return "< 1m"
	}
	totalMinutes := int(d.Minutes())
	totalDays := totalMinutes / (minutesPerHour * hoursPerDay)

	if totalDays >= daysPerMonth*monthsPerYear {
		years := totalDays / (daysPerMonth * monthsPerYear)
		months := (totalDays % (daysPerMonth * monthsPerYear)) / daysPerMonth
		if months > 0 {
			return fmt.Sprintf("%dy %dmo", years, months)
		}
		return fmt.Sprintf("%dy", years)
	}

	if totalDays >= daysPerMonth {
		months := totalDays / daysPerMonth
		days := totalDays % daysPerMonth
		if days > 0 {
			return fmt.Sprintf("%dmo %dd", months, days)
		}
		return fmt.Sprintf("%dmo", months)
	}

	hours := (totalMinutes % (minutesPerHour * hoursPerDay)) / minutesPerHour
	minutes := totalMinutes % minutesPerHour

	switch {
	case totalDays > 0 && hours > 0:
		return fmt.Sprintf("%dd %dh", totalDays, hours)
	case totalDays > 0:
		return fmt.Sprintf("%dd", totalDays)
	case hours > 0 && minutes > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}
