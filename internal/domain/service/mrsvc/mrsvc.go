// Package mrsvc owns the MergeRequest service port and its configuration types.
// Adapters in internal/adapters/ implement MergeRequestSource; the TUI and
// future handlers depend only on this package — never on concrete infra.
package mrsvc

import (
	"context"
	"time"

	"github.com/ceffo/mrboard/internal/domain"
)

// FetchOptions controls what FetchAll returns.
type FetchOptions struct {
	// IncludeReviewerMRs, when true, also fetches MRs where the current user
	// is a reviewer (in addition to MRs authored by configured sources).
	IncludeReviewerMRs bool

	// IncludeAssignedMRs, when true, also fetches the MRs the current user is
	// assigned to in any project, whoever authored them. They count as the
	// board's own MRs, not as reviewer-sourced ones.
	IncludeAssignedMRs bool

	// Previous is the last-known snapshot, keyed by domain.MRKey, that the
	// adapter may diff against to avoid re-fetching unchanged data (see
	// docs/adr/0005). Nil means an unconditional full fetch.
	Previous []domain.MergeRequest

	// ForceStale lists MR keys that must be treated as changed for this fetch
	// even if their phase-1 updatedAt matches Previous. Used by the write-race
	// dirty-set guard (docs/adr/0005, "The write race that ungating creates")
	// to force a fresh phase-2 fetch for MRs with an unconfirmed local write.
	ForceStale []domain.MRKey

	// Cold, when true, bypasses the adapter's own on-disk caches (e.g. each
	// project's .gitattributes) for this fetch; fresh results still replace the
	// cached ones. It does not touch Previous: pass nil to bypass the snapshot too.
	Cold bool

	// MergedSince, when set, also lists the MRs merged at or after it over the
	// same sources, through the same dedup and exclusions. Merged MRs carry
	// MergedAt, get the review-size stage and skip phase-2 discussions: the thin
	// listing holds everything the review load reads. Zero lists open MRs only.
	// Previous may hold merged MRs too; their cached diff stats are reused while
	// the head SHA matches.
	MergedSince time.Time
}

// MergeRequestSource is the driven port for fetching MR data.
type MergeRequestSource interface {
	// FetchAll retrieves all open MRs from all configured sources.
	// Partial results are valid: non-nil MRs may accompany non-nil errors.
	FetchAll(ctx context.Context, opts FetchOptions) ([]domain.MergeRequest, []error)

	// GetDetail fetches the description and discussion threads for a single MR.
	GetDetail(ctx context.Context, projectID, mrIID int64) (description string, threads []domain.Thread, err error)

	// FetchMR fetches a single MR by project ID and MR IID.
	FetchMR(ctx context.Context, projectID int64, mrIID int64) (domain.MergeRequest, error)

	// GetProjectMembers returns all project members.
	GetProjectMembers(ctx context.Context, projectID int64) ([]domain.ProjectMember, error)

	// SaveApprovers makes the given user IDs the members of the MR's managed approval rule
	// (domain.ManagedApproverRuleName), requiring as many approvals as there are members.
	// Creates the rule if it doesn't exist; updates it if it does. It never updates or
	// deletes any other approval rule.
	SaveApprovers(ctx context.Context, projectID int64, mrIID int64, userIDs []int64) error

	// GetDiff fetches diff refs and per-file diffs for a single MR.
	GetDiff(ctx context.Context, projectID, mrIID int64) (domain.MRDiff, error)

	// GetFileContent fetches the raw content of a file at a given ref (SHA or branch).
	GetFileContent(ctx context.Context, projectID int64, path, ref string) ([]byte, error)

	// SetReviewers replaces the MR's reviewer set with the given user IDs.
	// An empty slice clears all reviewers.
	SetReviewers(ctx context.Context, projectID int64, mrIID int64, userIDs []int64) error

	// ResolveUsers looks up GitLab users by username (instance-wide).
	// Unknown usernames are omitted from the result; callers can diff against
	// the input to detect invalid entries.
	ResolveUsers(ctx context.Context, usernames []string) ([]domain.User, error)

	// UpdateDescription replaces the MR's description text.
	UpdateDescription(ctx context.Context, projectID, mrIID int64, description string) error

	// Undraft marks an MR as ready for review, moving it out of PhaseDraft.
	Undraft(ctx context.Context, projectID, mrIID int64) error
}

// SourceType identifies the kind of GitLab entity a source represents.
type SourceType string

// Valid SourceType values.
const (
	SourceTypeGroup SourceType = "group"
	SourceTypeUser  SourceType = "user"
)

// Source describes a single source of MRs.
// IDs holds one or more group paths (for SourceTypeGroup) or usernames (for SourceTypeUser).
type Source struct {
	Type SourceType
	IDs  []string
}

// Config is the service-level configuration for the MR fetching logic.
type Config struct {
	Sources         []Source
	ExcludedAuthors []string
	CurrentUser     string
}
