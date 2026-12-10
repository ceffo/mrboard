package gitlabadpt

import (
	"context"
	"log/slog"
	"time"
)

// listAssignedMRs lists the open MRs the board's own user is assigned to, in any
// project: GraphQL first, REST on failure, archived projects skipped. Nothing is
// listed without an AssigneeUsername.
func (a *GitLabAdapter) listAssignedMRs(ctx context.Context, logger *slog.Logger) sourceResult {
	if a.cfg.AssigneeUsername == "" {
		return sourceResult{}
	}
	return a.fetchSourceViaGQL(ctx, a.cfg.AssigneeUsername, "assigned",
		a.client.FetchAssignedMRsThinGraphQL, a.fetchAssignedSourceREST, logger, time.Now())
}

// fetchAssignedSourceREST is the REST fallback for assigned MRs.
func (a *GitLabAdapter) fetchAssignedSourceREST(
	ctx context.Context, username string, logger *slog.Logger, start time.Time,
) sourceResult {
	return a.fetchSourceViaREST(ctx, username, "assigned", a.client.ListAssignedMRs, logger, start)
}
