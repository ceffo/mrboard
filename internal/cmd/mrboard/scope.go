package mrboardcmd

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/ceffo/mrboard/internal/core"
	"github.com/ceffo/mrboard/internal/domain"
)

// fetchScopeOverrides replace the TUI's saved fetch-scope settings when set:
// which MRs beyond the configured sources a fetch lists.
type fetchScopeOverrides struct {
	reviewerMRs *bool
	assignedMRs *bool
}

// addScopeFlags registers the fetch-scope flags every fetching command shares.
func addScopeFlags(cmd *cobra.Command, reviewerMRs, assignedMRs *bool) {
	cmd.Flags().BoolVar(reviewerMRs, "reviewer-mrs", false,
		"include reviewer-sourced MRs (default: the TUI's saved setting)")
	cmd.Flags().BoolVar(assignedMRs, "assigned-mrs", false,
		"include the MRs current_user is assigned to in any project (default: the TUI's saved setting, on)")
}

// scopeOverridesFromFlags keeps the fetch-scope flags the user actually passed.
func scopeOverridesFromFlags(cmd *cobra.Command, reviewerMRs, assignedMRs *bool) fetchScopeOverrides {
	var o fetchScopeOverrides
	if cmd.Flags().Changed("reviewer-mrs") {
		o.reviewerMRs = reviewerMRs
	}
	if cmd.Flags().Changed("assigned-mrs") {
		o.assignedMRs = assignedMRs
	}
	return o
}

// request is the fetch the saved state asks for, with the overrides applied.
func (o fetchScopeOverrides) request(state domain.AppState) fetchRequest {
	req := fetchRequest{
		includeReviewerMRs: state.IncludeReviewerMRs,
		includeAssignedMRs: !state.ExcludeAssignedMRs,
	}
	if o.reviewerMRs != nil {
		req.includeReviewerMRs = *o.reviewerMRs
	}
	if o.assignedMRs != nil {
		req.includeAssignedMRs = *o.assignedMRs
	}
	return req
}

// savedSprintKeys is the issue-key set the board's saved sprint filter keeps, or
// nil when the filter is off or there is nothing to filter by. As on the board,
// a sprint that cannot be read leaves the filter inert rather than hiding every
// MR; the reason goes to warn.
func savedSprintKeys(ctx context.Context, c *core.Core, state domain.AppState, warn io.Writer) map[string]bool {
	if !state.SprintFilter || c.TicketEnricher == nil || c.Config.Jira.BoardID == 0 {
		return nil
	}
	sprint, err := c.TicketEnricher.GetActiveSprint(ctx, c.Config.Jira.BoardID)
	if err != nil {
		fmt.Fprintf(warn, "mrboard: sprint filter not applied, reading the active sprint: %v\n", err)
		return nil
	}
	if sprint == nil {
		return nil
	}
	keys := make(map[string]bool, len(sprint.IssueKeys))
	for _, k := range sprint.IssueKeys {
		keys[k] = true
	}
	return keys
}
