package mrboardcmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/ceffo/mrboard/internal/core"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
)

func buildFetchCmd() *cobra.Command {
	var reviewerMRs, assignedMRs bool
	var cold bool
	var filtered bool
	var view string
	var verbose bool
	var mergedSince string
	var needsMyReview bool
	cmd := &cobra.Command{
		Use:   "fetch",
		Short: "Fetch MRs and print as JSON, mirroring the TUI's own fetch",
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := fetchCmdOptions{
				cold: cold, filtered: filtered, verbose: verbose, needsMyReview: needsMyReview,
			}
			if mergedSince != "" {
				since, err := parseMergedSince(mergedSince)
				if err != nil {
					return err
				}
				opts.mergedSince = since
			}
			opts.scope = scopeOverridesFromFlags(cmd, &reviewerMRs, &assignedMRs)
			if cmd.Flags().Changed("view") {
				mode, err := parseViewMode(view)
				if err != nil {
					return err
				}
				opts.viewOverride = &mode
			}
			return execFetch(cmd.Context(), opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	cmd.Flags().BoolVar(&filtered, "filtered", false,
		"apply the TUI's saved view mode, filters and sort, as the board does")
	cmd.Flags().StringVar(&view, "view", "",
		"override the saved view mode: \"mine\" or \"all\" (implies --filtered)")
	addScopeFlags(cmd, &reviewerMRs, &assignedMRs)
	cmd.Flags().BoolVar(&cold, "cold", false,
		"ignore the on-disk snapshot, merged snapshot and .gitattributes caches and recompute every MR "+
			"from scratch, bypassing incremental fetch (docs/adr/0005)")
	cmd.Flags().StringVar(&mergedSince, "merged-since", "",
		"also list MRs merged on or after this date (YYYY-MM-DD, local time), "+
			"caching them in the merged snapshot tagged with that date")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false,
		"list each MR's counted and excluded files behind its review size")
	cmd.Flags().BoolVar(&needsMyReview, "needs-my-review", false,
		"keep only the MRs whose needs_my_review is true (requires current_user); "+
			"applied after --filtered and --view")
	return cmd
}

// fetchCmdOptions controls how closely this one-shot dump mirrors the TUI's
// own fetch, so reviewer-state and other discussion-derived bugs can be
// reproduced from the CLI without driving the interactive board.
type fetchCmdOptions struct {
	// scope replaces the TUI's saved fetch-scope settings for this run.
	scope fetchScopeOverrides
	// cold, when true, fetches with no Previous snapshot and bypasses the
	// adapter's .gitattributes cache — every MR is recomputed from scratch
	// instead of reusing the on-disk caches.
	cold bool
	// filtered, when true, runs the fetched MRs through the same filter and sort
	// the board applies, using the TUI's saved state, sprint filter included.
	filtered bool
	// viewOverride, when set, replaces the saved view mode and implies filtered.
	viewOverride *domain.ViewMode
	// verbose, when true, lists the counted and excluded files behind each MR's
	// review size.
	verbose bool
	// mergedSince, when set, also lists the MRs merged on or after it.
	mergedSince time.Time
	// needsMyReview, when true, keeps only the MRs the current user is expected
	// to review (domain.MergeRequest.NeedsReviewBy), after any board filtering.
	needsMyReview bool
}

// errNoCurrentUser is returned by --needs-my-review when no current_user is
// configured: without it the predicate is false for every MR.
var errNoCurrentUser = errors.New("mrboard: --needs-my-review requires current_user to be set in the config")

// parseMergedSince reads a YYYY-MM-DD date as midnight local time: an MR counts
// from the start of that day wherever it is run.
func parseMergedSince(s string) (time.Time, error) {
	t, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("mrboard: --merged-since must be a YYYY-MM-DD date, got %q", s)
	}
	return t, nil
}

// fetchRequest is what one CLI fetch asks of the MR source.
type fetchRequest struct {
	includeReviewerMRs bool
	includeAssignedMRs bool
	// cold bypasses every cache: no previous snapshot is diffed against, and the
	// adapter re-reads its own on-disk caches.
	cold bool
	// mergedSince, when set, also lists the MRs merged on or after it.
	mergedSince time.Time
}

// fetchMRs is the fetch every CLI command shares. It diffs against the board
// snapshot and, with mergedSince set, the merged snapshot listed for that date;
// it then replaces the merged snapshot with the merged MRs it listed, only when
// the fetch returned no errors (a clean fetch with none saves an empty list).
// The board snapshot is read only: the TUI owns it. Partial-result errors come
// back alongside the MRs.
func fetchMRs(ctx context.Context, c *core.Core, req fetchRequest) ([]domain.MergeRequest, []error, error) {
	var previous []domain.MergeRequest
	if !req.cold {
		board, _, err := c.SnapshotStore.Load()
		if err != nil {
			return nil, nil, fmt.Errorf("mrboard: loading snapshot: %w", err)
		}
		previous = board
		if !req.mergedSince.IsZero() {
			merged, err := c.MergedSnapshotStore.Load(req.mergedSince)
			if err != nil {
				return nil, nil, fmt.Errorf("mrboard: loading merged snapshot: %w", err)
			}
			previous = append(previous, merged...)
		}
	}

	mrs, errs := c.MRSource.FetchAll(ctx, mrsvc.FetchOptions{
		IncludeReviewerMRs: req.includeReviewerMRs,
		IncludeAssignedMRs: req.includeAssignedMRs,
		Previous:           previous,
		Cold:               req.cold,
		MergedSince:        req.mergedSince,
	})
	if !req.mergedSince.IsZero() && len(errs) == 0 {
		if err := c.MergedSnapshotStore.Save(req.mergedSince, domain.MergedMRs(mrs)); err != nil {
			errs = append(errs, fmt.Errorf("saving merged snapshot: %w", err))
		}
	}
	return mrs, errs, nil
}

func parseViewMode(s string) (domain.ViewMode, error) {
	switch s {
	case "mine":
		return domain.ViewMine, nil
	case "all":
		return domain.ViewAll, nil
	}
	return domain.ViewAll, fmt.Errorf("mrboard: --view must be \"mine\" or \"all\", got %q", s)
}

// boardFilterOptions builds the filter the board would apply for the saved
// state. A view mode of "mine" without a current user degrades to "all", as the
// TUI does at startup. The saved sprint filter stays inert until the caller
// sets SprintKeys.
func boardFilterOptions(
	state domain.AppState, viewMode domain.ViewMode, currentUser string, km domain.TicketKeyMatcher,
) mrsvc.FilterOptions {
	if viewMode == domain.ViewMine && currentUser == "" {
		viewMode = domain.ViewAll
	}
	return mrsvc.FilterOptions{
		MyView:             viewMode == domain.ViewMine,
		CurrentUser:        currentUser,
		SortField:          state.SortField,
		SortDesc:           state.SortDesc,
		Phases:             state.Filter.Phases,
		Lanes:              state.Filter.Lanes,
		ExcludedAssignees:  state.Filter.ExcludedAssignees,
		ExcludedReviewers:  state.Filter.ExcludedReviewers,
		ExcludedTicketKeys: state.Filter.ExcludedTicketKeys,
		ExcludeTicketless:  state.Filter.ExcludeTicketless,
		SprintFilter:       state.SprintFilter,
		KeyMatcher:         km,
	}
}

// errFetchFailed is returned when the fetch produced errors and no MRs. The
// errors themselves have already been written to stderr, and stdout is empty.
var errFetchFailed = errors.New("mrboard: fetch failed")

func execFetch(ctx context.Context, opts fetchCmdOptions, stdout, stderr io.Writer) error {
	c := ctx.Value(coreKey{}).(*core.Core)
	if opts.needsMyReview && c.Config.CurrentUser == "" {
		return errNoCurrentUser
	}

	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout(c))
	defer cancel()

	state, err := c.StateStore.Load()
	if err != nil {
		return fmt.Errorf("mrboard: loading app state: %w", err)
	}
	req := opts.scope.request(state)
	req.cold = opts.cold
	req.mergedSince = opts.mergedSince
	mrs, errs, err := fetchMRs(fetchCtx, c, req)
	if err != nil {
		return err
	}
	for _, e := range errs {
		fmt.Fprintf(stderr, "mrboard: fetch error: %v\n", e)
	}
	if len(mrs) == 0 && len(errs) > 0 {
		return errFetchFailed
	}
	if opts.filtered || opts.viewOverride != nil {
		viewMode := state.ViewMode
		if opts.viewOverride != nil {
			viewMode = *opts.viewOverride
		}
		km := domain.NewTicketKeyMatcher(c.Config.Jira.CaseInsensitiveTicketMatch)
		filter := boardFilterOptions(state, viewMode, c.Config.CurrentUser, km)
		filter.SprintKeys = savedSprintKeys(fetchCtx, c, state, stderr)
		mrs = mrsvc.FilterAndSort(mrs, filter)
	}
	if opts.needsMyReview {
		mrs = needingReviewBy(mrs, c.Config.CurrentUser)
	}
	rs := c.Config.ReviewSize
	sizing := sizeOptions{
		exclusions: rs.ExclusionsFor(),
		thresholds: rs.Buckets.Thresholds(),
		verbose:    opts.verbose,
	}
	return printJSON(stdout, mrs, c.Config.CurrentUser, sizing)
}

// needingReviewBy keeps, in order, the MRs username is expected to review.
func needingReviewBy(mrs []domain.MergeRequest, username string) []domain.MergeRequest {
	kept := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if mr.NeedsReviewBy(username) {
			kept = append(kept, mr)
		}
	}
	return kept
}

// sizeOptions controls how fetch output reports each MR's review size
// (docs/adr/0015, "Review size metric").
type sizeOptions struct {
	exclusions domain.SizeExclusionsFor
	thresholds domain.SizeThresholds
	verbose    bool
}

func printJSON(w io.Writer, mrs []domain.MergeRequest, currentUser string, sizing sizeOptions) error {
	out := make([]mrJSON, 0, len(mrs))
	for _, mr := range mrs {
		out = append(out, toMRJSON(mr, currentUser, sizing))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

type mrJSON struct {
	ID                int            `json:"id"`
	IID               int            `json:"iid"`
	ProjectPath       string         `json:"project_path"`
	Title             string         `json:"title"`
	WebURL            string         `json:"web_url"`
	HeadSHA           string         `json:"head_sha"`
	UpdatedAt         string         `json:"updated_at"`
	Phase             string         `json:"phase"`
	Author            string         `json:"author"`
	ReviewerStates    []reviewerJSON `json:"reviewer_states"`
	ApprovalsRequired int            `json:"approvals_required"`
	TimeInPhase       *string        `json:"time_in_phase"`
	TimeOpen          string         `json:"time_open"`
	// MergedAt is null for an open MR; RFC 3339 for a merged one (--merged-since).
	MergedAt     *string           `json:"merged_at"`
	RoundTrips   int               `json:"round_trips"`
	Participants []participantJSON `json:"participants"`
	// Roles, Lane, NeedsAttention and NeedsMyReview are relative to the
	// configured current_user; with none set Roles is [], Lane null and both
	// booleans false.
	Roles          []domain.Role `json:"roles"`
	Lane           *string       `json:"lane"`
	NeedsAttention bool          `json:"needs_attention"`
	NeedsMyReview  bool          `json:"needs_my_review"`
	// ReviewSize is null when the MR's diff stats are unknown, and SizeBucket is
	// then "?". SizeFiles is set in verbose mode for an MR of known size.
	ReviewSize *int           `json:"review_size"`
	SizeBucket string         `json:"size_bucket"`
	SizeFiles  *sizeFilesJSON `json:"size_files,omitempty"`
}

// participantJSON is one user who took part in an MR's review.
type participantJSON struct {
	Username string `json:"username"`
	Approved bool   `json:"approved"`
}

// sizeFilesJSON lists the files behind an MR's review size.
type sizeFilesJSON struct {
	Counted  []domain.FileDiffStat `json:"counted"`
	Excluded []domain.FileDiffStat `json:"excluded"`
}

type reviewerJSON struct {
	Username   string `json:"username"`
	State      string `json:"state"`
	IsApprover bool   `json:"is_approver"`
	// WaitingSince is when State began; null for an approved reviewer.
	WaitingSince *string `json:"waiting_since"`
}

func mergedAtJSON(mr domain.MergeRequest) *string {
	return timeJSON(mr.MergedAt)
}

// timeJSON formats t as RFC 3339, or null when it is unknown.
func timeJSON(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

// durationSinceJSON formats the time elapsed since t, or null when it is unknown.
func durationSinceJSON(t, now time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := domain.FormatDuration(now.Sub(t))
	return &s
}

func toMRJSON(mr domain.MergeRequest, currentUser string, sizing sizeOptions) mrJSON {
	reviewers := make([]reviewerJSON, 0, len(mr.Reviewers))
	approvalsRequired := 0
	for _, r := range mr.Reviewers {
		if r.IsApprover {
			approvalsRequired++
		}
		reviewers = append(reviewers, reviewerJSON{
			Username:     r.Username,
			State:        r.State.String(),
			IsApprover:   r.IsApprover,
			WaitingSince: timeJSON(r.WaitingSince),
		})
	}
	roles := append([]domain.Role{}, mr.RolesOf(currentUser)...)
	participants := make([]participantJSON, 0, len(mr.Participants))
	for _, p := range mr.Participants {
		participants = append(participants, participantJSON(p))
	}
	var lane *string
	if l, ok := mr.LaneFor(currentUser); ok {
		s := l.String()
		lane = &s
	}
	now := time.Now()
	m := mr.MeasureReviewSize(sizing.exclusions.Of(mr))
	var reviewSize *int
	var sizeFiles *sizeFilesJSON
	if m.Size.Known {
		lines := m.Size.Lines
		reviewSize = &lines
		if sizing.verbose {
			sizeFiles = &sizeFilesJSON{
				Counted:  append([]domain.FileDiffStat{}, m.Counted...),
				Excluded: append([]domain.FileDiffStat{}, m.Excluded...),
			}
		}
	}
	return mrJSON{
		ID:                mr.ID,
		IID:               mr.IID,
		ProjectPath:       mr.ProjectPath,
		HeadSHA:           mr.HeadSHA,
		UpdatedAt:         mr.UpdatedAt.Format(time.RFC3339),
		Title:             mr.Title,
		WebURL:            mr.WebURL,
		Phase:             mr.Phase.String(),
		Author:            mr.Author,
		ReviewerStates:    reviewers,
		ApprovalsRequired: approvalsRequired,
		TimeInPhase:       durationSinceJSON(mr.PhaseSince(), now),
		TimeOpen:          domain.FormatDuration(now.Sub(mr.OpenSince())),
		MergedAt:          mergedAtJSON(mr),
		RoundTrips:        mr.RoundTripCount,
		Participants:      participants,
		Roles:             roles,
		Lane:              lane,
		NeedsAttention:    mr.NeedsAttention(currentUser),
		NeedsMyReview:     mr.NeedsReviewBy(currentUser),
		ReviewSize:        reviewSize,
		SizeBucket:        string(sizing.thresholds.Bucket(m.Size)),
		SizeFiles:         sizeFiles,
	}
}
