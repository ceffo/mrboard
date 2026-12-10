package gitlab

import (
	"context"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"
)

// MRLister covers discovery: fetching lists of MRs from group and user sources.
type MRLister interface {
	ListGroupMRs(ctx context.Context, groupID, excludedAuthor string) ([]*gl.BasicMergeRequest, error)
	ListUserMRs(ctx context.Context, username string) ([]*gl.BasicMergeRequest, error)
	ListReviewerMRs(ctx context.Context, username string) ([]*gl.BasicMergeRequest, error)
	ListNonArchivedProjectIDs(ctx context.Context, groupID string) (map[int64]bool, error)
	IsProjectArchived(ctx context.Context, projectID int64) (bool, error)
	FetchUserMRsGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error)
	FetchReviewerMRsGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error)
	// FetchUserMRsThinGraphQL and FetchReviewerMRsThinGraphQL are the phase-1 listing
	// queries: same fields as their fat counterparts minus discussions.
	FetchUserMRsThinGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error)
	FetchReviewerMRsThinGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error)
	// FetchUserMergedMRsGraphQL, FetchReviewerMergedMRsGraphQL and
	// FetchGroupMergedMRsGraphQL list MRs merged at or after mergedAfter with the
	// thin fields plus mergedAt (docs/adr/0015, "Fetch placement and caching").
	FetchUserMergedMRsGraphQL(ctx context.Context, username string, mergedAfter time.Time) ([]GQLMergeRequest, error)
	FetchReviewerMergedMRsGraphQL(
		ctx context.Context, username string, mergedAfter time.Time,
	) ([]GQLMergeRequest, error)
	FetchGroupMergedMRsGraphQL(ctx context.Context, groupID string, mergedAfter time.Time) ([]GQLMergeRequest, error)
	// FetchAssignedMRsThinGraphQL, ListAssignedMRs and FetchAssignedMergedMRsGraphQL
	// list the MRs a user is assigned to in any project: the thin open listing,
	// its REST fallback, and the merged-since listing.
	FetchAssignedMRsThinGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error)
	ListAssignedMRs(ctx context.Context, username string) ([]*gl.BasicMergeRequest, error)
	FetchAssignedMergedMRsGraphQL(
		ctx context.Context, username string, mergedAfter time.Time,
	) ([]GQLMergeRequest, error)
}

// MREnricher covers enrichment: fetching full details for a single MR.
type MREnricher interface {
	GetMR(ctx context.Context, projectID, mrIID int64) (*gl.BasicMergeRequest, error)
	GetMRDiscussions(ctx context.Context, projectID, mrIID int64) ([]*gl.Discussion, error)
	GetMRApprovals(ctx context.Context, projectID, mrIID int64) (*gl.MergeRequestApprovals, error)
	// GetMRApprovalRules returns the MR's own rules: empty for an MR that has
	// never overridden its project's rules. Use it to edit rules, not to read
	// who must approve.
	GetMRApprovalRules(ctx context.Context, projectID, mrIID int64) ([]*gl.MergeRequestApprovalRule, error)
	// GetMRApprovalStateRules returns the rules GitLab enforces on the MR,
	// including project rules it inherits.
	GetMRApprovalStateRules(ctx context.Context, projectID, mrIID int64) ([]*gl.MergeRequestApprovalRule, error)
	// ListMRNotes returns every note on the MR, oldest first.
	ListMRNotes(ctx context.Context, projectID, mrIID int64) ([]*gl.Note, error)
	GetMRDescription(ctx context.Context, projectID, mrIID int64) (string, error)
	GetMRDiffs(ctx context.Context, projectID, mrIID int64) ([]*gl.MergeRequestDiff, error)
	GetMRDiffRefs(ctx context.Context, projectID, mrIID int64) (baseSHA, headSHA string, err error)
	GetRawFileContent(ctx context.Context, projectID int64, path, ref string) ([]byte, error)
	// FetchMRsDiscussionsGraphQL completes N phase-1 thin MRs with their
	// discussions — the one field the thin listing query omits — in a single
	// aliased GraphQL request (phase 2, docs/adr/0005).
	FetchMRsDiscussionsGraphQL(ctx context.Context, reqs []MRDiscussionsRequest) ([]MRDiscussionsResult, error)
	// FetchMRsDiffStatsGraphQL fetches the per-file diff stats of N MRs in a
	// single aliased GraphQL request (docs/adr/0015, "Fetch placement and caching").
	FetchMRsDiffStatsGraphQL(ctx context.Context, reqs []MRDiffStatsRequest) ([]MRDiffStatsResult, error)
	// FetchGitAttributesGraphQL reads the root .gitattributes of N (project, ref)
	// pairs in a single aliased GraphQL request (docs/adr/0015, "Fetch placement
	// and caching").
	FetchGitAttributesGraphQL(ctx context.Context, reqs []GitAttributesRequest) ([]GitAttributesResult, error)
}

// MRWriter covers mutations: writing approval rules, reviewer lists, and fetching editable project members.
type MRWriter interface {
	GetProjectMembers(ctx context.Context, projectID int64, minAccessLevel int) ([]*gl.ProjectMember, error)
	CreateMRApprovalRule(
		ctx context.Context, projectID, mrIID int64, payload MRApprovalRulePayload,
	) (*gl.MergeRequestApprovalRule, error)
	UpdateMRApprovalRule(ctx context.Context, projectID, mrIID, ruleID int64, payload MRApprovalRulePayload) error
	DeleteMRApprovalRule(ctx context.Context, projectID, mrIID, ruleID int64) error
	// CreateMRNote adds a note to the MR; an internal note is visible only to project members.
	CreateMRNote(ctx context.Context, projectID, mrIID int64, body string, internal bool) (*gl.Note, error)
	DeleteMRNote(ctx context.Context, projectID, mrIID, noteID int64) error
	// CurrentUserAccessLevel returns the authenticated user's effective access
	// level on the project (a gl.AccessLevelValue), 0 when not a member.
	CurrentUserAccessLevel(ctx context.Context, projectID int64) (int, error)
	// SetMRReviewers replaces the MR's reviewer set with the given user IDs.
	// An empty slice clears all reviewers.
	SetMRReviewers(ctx context.Context, projectID, mrIID int64, userIDs []int64) error
	// ListUsersByUsername looks up a GitLab user by exact username.
	// Returns nil, nil if no user is found.
	ListUsersByUsername(ctx context.Context, username string) (*gl.User, error)
	// UpdateMRDescription replaces the body of an MR with the given description.
	UpdateMRDescription(ctx context.Context, projectID, mrIID int64, description string) error
	// Undraft marks an MR as ready for review. GitLab has no direct draft-toggle
	// field; this strips the Draft:/WIP: marker from the title instead, which is
	// what flips draft state server-side.
	Undraft(ctx context.Context, projectID, mrIID int64) error
}
