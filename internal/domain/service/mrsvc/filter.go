package mrsvc

import (
	"sort"

	"github.com/ceffo/mrboard/internal/domain"
)

// FilterOptions controls which MRs are shown and in what order.
// The zero value shows all MRs sorted by repo+IID ascending.
type FilterOptions struct {
	MyView      bool
	CurrentUser string
	SortField   string // "repo_iid" | "author" | "age"
	SortDesc    bool
	// OnlyAuthor and OnlyTicketKey keep MRs matching the responsible person's
	// username and extracted ticket key. Empty values leave those dimensions unrestricted.
	OnlyAuthor    string
	OnlyTicketKey string
	// Phases restricts visible open MRs to those whose Phase is true in the map.
	// A merged MR has no phase and is never narrowed by it.
	// nil or empty map means all phases are shown. Phases are the team view's
	// columns, so the point of view (MyView with a CurrentUser), whose columns
	// are lanes, ignores them and uses Lanes instead.
	Phases map[domain.MRPhase]bool
	// Lanes restricts the point of view's open MRs to those whose lane, from
	// CurrentUser's side, is true in the map. A merged MR has no lane and is never
	// narrowed by it. nil or empty map means all lanes are shown. The team view
	// ignores it.
	Lanes map[domain.Lane]bool
	// ExcludedAssignees hides MRs whose assignee is in the set.
	// nil or empty slice means every assignee is shown.
	ExcludedAssignees []string
	// ExcludedReviewers hides MRs that include any of the given reviewer usernames.
	// nil or empty slice means every reviewer is shown.
	ExcludedReviewers []string
	// ExcludedTicketKeys hides MRs whose extracted issue ID is in the set.
	// nil or empty means no issue ID is excluded on its own account.
	ExcludedTicketKeys []string
	// ExcludeTicketless, when true, additionally hides MRs with no detectable
	// issue ID, combined with ExcludedTicketKeys the same way another key
	// would be: by OR.
	ExcludeTicketless bool
	// SprintFilter, when true and SprintKeys is non-empty, shows only MRs whose
	// extracted JIRA key is present in the active sprint.
	SprintFilter bool
	// SprintKeys is the set of JIRA issue keys belonging to the active sprint.
	// Applied only when SprintFilter is true and the set is non-empty.
	SprintKeys map[string]bool
	// KeyMatcher extracts an MR's ticket key from its title for ticket filters.
	// The zero value is case-sensitive.
	KeyMatcher domain.TicketKeyMatcher
}

// FilterAndSort applies all active filters and then sorts the slice.
// It always returns a new slice; mrs is never mutated.
func FilterAndSort(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	mrs = filterByMyView(mrs, opts)
	mrs = filterByPhases(mrs, opts)
	mrs = filterByLanes(mrs, opts)
	mrs = filterByAssignees(mrs, opts)
	mrs = filterByReviewers(mrs, opts)
	mrs = filterByTicket(mrs, opts)
	mrs = filterBySprint(mrs, opts)
	return sortedMRs(mrs, opts.SortField, opts.SortDesc)
}

func pointOfView(opts FilterOptions) bool { return opts.MyView && opts.CurrentUser != "" }

func filterByMyView(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if !pointOfView(opts) {
		return mrs
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if mr.Concerns(opts.CurrentUser) {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

func filterByPhases(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if len(opts.Phases) == 0 || pointOfView(opts) {
		return mrs
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if mr.Merged() || opts.Phases[mr.Phase] {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

func filterByLanes(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if len(opts.Lanes) == 0 || !pointOfView(opts) {
		return mrs
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if mr.Merged() {
			filtered = append(filtered, mr)
			continue
		}
		if lane, ok := mr.LaneFor(opts.CurrentUser); ok && opts.Lanes[lane] {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

func filterByAssignees(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if len(opts.ExcludedAssignees) == 0 && opts.OnlyAuthor == "" {
		return mrs
	}
	excluded := make(map[string]bool, len(opts.ExcludedAssignees))
	for _, a := range opts.ExcludedAssignees {
		excluded[a] = true
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		author := mr.AuthorUsername()
		if !excluded[author] && (opts.OnlyAuthor == "" || author == opts.OnlyAuthor) {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

func filterByReviewers(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if len(opts.ExcludedReviewers) == 0 {
		return mrs
	}
	excluded := make(map[string]bool, len(opts.ExcludedReviewers))
	for _, r := range opts.ExcludedReviewers {
		excluded[r] = true
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		hasExcludedReviewer := false
		for _, r := range mr.Reviewers {
			if excluded[r.Username] {
				hasExcludedReviewer = true
				break
			}
		}
		if !hasExcludedReviewer {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

// filterByTicket applies the exact ticket scope and saved issue ID exclusions.
func filterByTicket(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if opts.OnlyTicketKey == "" && !opts.ExcludeTicketless && len(opts.ExcludedTicketKeys) == 0 {
		return mrs
	}
	excluded := make(map[string]bool, len(opts.ExcludedTicketKeys))
	for _, k := range opts.ExcludedTicketKeys {
		excluded[k] = true
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		k := opts.KeyMatcher.ExtractFromTitle(mr.Title)
		if opts.OnlyTicketKey != "" && k != opts.OnlyTicketKey {
			continue
		}
		if (k == "" && opts.ExcludeTicketless) || (k != "" && excluded[k]) {
			continue
		}
		filtered = append(filtered, mr)
	}
	return filtered
}

func filterBySprint(mrs []domain.MergeRequest, opts FilterOptions) []domain.MergeRequest {
	if !opts.SprintFilter || len(opts.SprintKeys) == 0 {
		return mrs
	}
	filtered := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if k := opts.KeyMatcher.ExtractFromTitle(mr.Title); k != "" && opts.SprintKeys[k] {
			filtered = append(filtered, mr)
		}
	}
	return filtered
}

// BuildUserMap creates a username → full-name lookup table from all author, assignee, and reviewer info in the MR list.
func BuildUserMap(mrs []domain.MergeRequest) map[string]string {
	m := make(map[string]string)
	for _, mr := range mrs {
		if mr.Author != "" && mr.AuthorName != "" {
			m[mr.Author] = mr.AuthorName
		}
		if mr.Assignee != "" && mr.AssigneeName != "" {
			m[mr.Assignee] = mr.AssigneeName
		}
		for _, r := range mr.Reviewers {
			if r.Username != "" && r.Name != "" {
				m[r.Username] = r.Name
			}
		}
	}
	return m
}

// DisplayName returns the full name for username from userMap, or username if not found.
func DisplayName(userMap map[string]string, username string) string {
	if n, ok := userMap[username]; ok {
		return n
	}
	return username
}

func sortedMRs(mrs []domain.MergeRequest, field string, desc bool) []domain.MergeRequest {
	out := make([]domain.MergeRequest, len(mrs))
	copy(out, mrs)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		var less, equal bool
		switch field {
		case "assignee":
			aa, ba := a.AuthorUsername(), b.AuthorUsername()
			less, equal = aa < ba, aa == ba
		case "age":
			less, equal = b.OpenSince().Before(a.OpenSince()), a.OpenSince().Equal(b.OpenSince())
		default: // "repo_iid"
			if a.ProjectPath != b.ProjectPath {
				less = a.ProjectPath < b.ProjectPath
			} else {
				less, equal = a.IID < b.IID, a.IID == b.IID
			}
		}
		if !equal {
			if desc {
				return !less
			}
			return less
		}
		// Tiebreaker: repo asc, IID asc.
		if a.ProjectPath != b.ProjectPath {
			return a.ProjectPath < b.ProjectPath
		}
		return a.IID < b.IID
	})
	return out
}
