package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	ilog "github.com/ceffo/mrboard/internal/log"
)

// gqlAssignedMRsThinQuery is the thin listing (see gqlUserMRsThinQuery) over the
// MRs a user is assigned to, in any project. The connection is aliased "mrs" so
// the response decodes without a type of its own per connection name.
var gqlAssignedMRsThinQuery = strings.Replace(gqlReviewerMRsThinQuery,
	"reviewRequestedMergeRequests", "mrs: assignedMergeRequests", 1)

// gqlAssignedMergedMRsQuery lists the MRs a user is assigned to and that merged
// at or after a date, with the merged listing's fields.
var gqlAssignedMergedMRsQuery = mergedListQuery("username", "String!",
	"user(username: $username)", "assignedMergeRequests", "")

type gqlAssignedMRsResponse struct {
	Data struct {
		User *struct {
			MRs struct {
				Nodes []GQLMergeRequest `json:"nodes"`
			} `json:"mrs"`
		} `json:"user"`
	} `json:"data"`
	Errors []gqlError `json:"errors"`
}

// FetchAssignedMRsThinGraphQL fetches the open MRs username is assigned to, in
// any project, via the thin GraphQL query (no discussions) used for phase-1
// listing. A user GitLab does not know yields no MRs and no error.
func (c *Client) FetchAssignedMRsThinGraphQL(ctx context.Context, username string) ([]GQLMergeRequest, error) {
	start := time.Now()
	c.logger.Debug("gitlab: graphql assigned MRs (thin)", "username", username)

	raw, err := c.doGQLRequest(ctx, gqlAssignedMRsThinQuery, username, "assigned MRs")
	if err != nil {
		return nil, err
	}
	var result gqlAssignedMRsResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("gitlab: graphql decode assigned MRs response: %w", err)
	}
	if len(result.Errors) > 0 {
		return nil, fmt.Errorf("gitlab: graphql assigned MRs errors for user %q: %s", username, result.Errors[0].Message)
	}
	if result.Data.User == nil {
		c.logger.Warn("gitlab: graphql user not found for assigned MRs", "username", username)
		return nil, nil
	}
	mrs := result.Data.User.MRs.Nodes
	c.logger.Debug("gitlab: graphql assigned MRs (thin) done",
		"username", username, "count", len(mrs), "duration", ilog.FmtDur(time.Since(start)))
	return mrs, nil
}

// ListAssignedMRs returns all open MRs username is assigned to, in any project.
// This is the REST fallback for FetchAssignedMRsThinGraphQL. REST filters
// assignees by ID only, so the username is resolved first; an unknown user
// yields no MRs and no error.
func (c *Client) ListAssignedMRs(ctx context.Context, username string) ([]*gl.BasicMergeRequest, error) {
	start := time.Now()
	c.logger.Debug("gitlab: list assigned MRs", "username", username)
	user, err := c.ListUsersByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("gitlab: list assigned MRs for %q: %w", username, err)
	}
	if user == nil {
		c.logger.Warn("gitlab: user not found for assigned MRs", "username", username)
		return nil, nil
	}
	mrs, err := c.listMRsPaged(ctx, &gl.ListMergeRequestsOptions{
		AssigneeID:  gl.AssigneeID(user.ID),
		State:       gl.Ptr("opened"),
		Scope:       gl.Ptr("all"),
		ListOptions: gl.ListOptions{PerPage: perPage},
	})
	elapsed := ilog.FmtDur(time.Since(start))
	if err != nil {
		c.logger.Error("gitlab: list assigned MRs error", "username", username, "duration", elapsed, "error", err)
		return nil, fmt.Errorf("gitlab: list assigned MRs for %q: %w", username, err)
	}
	c.logger.Debug("gitlab: list assigned MRs done", "username", username, "count", len(mrs), "duration", elapsed)
	return mrs, nil
}

// FetchAssignedMergedMRsGraphQL lists the MRs username is assigned to and that
// merged at or after mergedAfter.
func (c *Client) FetchAssignedMergedMRsGraphQL(
	ctx context.Context, username string, mergedAfter time.Time,
) ([]GQLMergeRequest, error) {
	return c.fetchMergedList(ctx, gqlAssignedMergedMRsQuery, "username", username, "assigned merged MRs", mergedAfter)
}
