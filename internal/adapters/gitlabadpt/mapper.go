package gitlabadpt

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/ceffo/mrboard/internal/domain"
	pkggitlab "github.com/ceffo/mrboard/pkg/gitlab"
)

const (
	// approversRuleName is the name of the single GitLab MR approval rule mrboard writes.
	// Reads union every rule on the MR; writes touch this rule and no other.
	approversRuleName = domain.ManagedApproverRuleName

	// ruleTypeRegular and gqlRuleTypeRegular are the REST rule_type and GraphQL type of a
	// user-defined approval rule, as opposed to the system-managed any_approver, code_owner
	// and report_approver rules. Only regular rules express a deliberate choice of approvers.
	ruleTypeRegular    = "regular"
	gqlRuleTypeRegular = "REGULAR"

	// GitLab system note bodies. The trailing text varies (several usernames, a
	// commit SHA), so all but approvedBody and unapprovedBody are prefixes.
	approvedBody          = "approved this merge request"
	unapprovedBody        = "unapproved this merge request"
	reviewRequestPrefix   = "requested review from @"
	reviewRemovalInfix    = "removed review request for @"
	approvalsResetPrefix  = "reset approvals from @"
	reviewCommentedPrefix = "left review comments"
	changesRequestedBody  = "requested changes"
	markedDraftPrefix     = "marked this merge request as **draft**"
	markedReadyPrefix     = "marked this merge request as **ready**"
)

// mentionPattern matches one @username in a system note.
var mentionPattern = regexp.MustCompile(`@([A-Za-z0-9_](?:[A-Za-z0-9_.-]*[A-Za-z0-9_-])?)`)

// detailedMergeStatusMergeable is the GitLab detailed_merge_status value that means the MR can be merged.
const detailedMergeStatusMergeable = "mergeable"

// systemNoteEvents returns the review actions a system note records, one per
// person it names; nil for a note that carries none.
func systemNoteEvents(body, author string, t time.Time) []domain.DiscussionEvent {
	one := func(kind domain.DiscussionEventKind, usernames ...string) []domain.DiscussionEvent {
		var events []domain.DiscussionEvent
		for _, u := range usernames {
			events = append(events, domain.DiscussionEvent{AuthorUsername: u, Timestamp: t, Kind: kind})
		}
		return events
	}
	switch {
	case body == approvedBody:
		return one(domain.KindApproval, author)
	case body == unapprovedBody:
		return one(domain.KindApprovalRevoked, author)
	case strings.HasPrefix(body, approvalsResetPrefix):
		return one(domain.KindApprovalRevoked, mentionedUsernames(body)...)
	case strings.HasPrefix(body, reviewCommentedPrefix), strings.HasPrefix(body, changesRequestedBody):
		return one(domain.KindReviewSubmitted, author)
	case strings.HasPrefix(body, markedDraftPrefix):
		return one(domain.KindMarkedDraft, author)
	case strings.HasPrefix(body, markedReadyPrefix):
		return one(domain.KindMarkedReady, author)
	}
	return one(domain.KindReviewRequest, requestedReviewers(body)...)
}

// noteEvents returns the review actions of one note. An approver-ledger entry
// (docs/adr/0014) is written by mrboard on its user's behalf, so it is not a
// comment of theirs.
func noteEvents(body, author string, system, resolved bool, t time.Time) []domain.DiscussionEvent {
	if system {
		return systemNoteEvents(body, author, t)
	}
	if _, isClaim := domain.ParseApproverClaim(body); isClaim {
		return nil
	}
	return []domain.DiscussionEvent{{
		AuthorUsername: author, Timestamp: t, Kind: domain.KindComment, Resolved: resolved,
	}}
}

// normalizeDiscussionEventsREST converts REST discussions to domain.DiscussionEvents.
// Notes of a resolved thread are flagged Resolved, so a resolved reviewer
// comment counts as participation without keeping the MR in NeedsAuthorAction.
func normalizeDiscussionEventsREST(discussions []*gl.Discussion) []domain.DiscussionEvent {
	var events []domain.DiscussionEvent
	for _, d := range discussions {
		resolved := len(d.Notes) > 0 && d.Notes[0].Resolvable && d.Notes[0].Resolved
		for _, note := range d.Notes {
			if note.CreatedAt == nil {
				continue
			}
			events = append(events,
				noteEvents(note.Body, note.Author.Username, note.System, resolved, *note.CreatedAt)...)
		}
	}
	return events
}

// normalizeDiscussionEventsGQL converts GQL discussions to domain.DiscussionEvents,
// flagging resolved threads like the REST version.
func normalizeDiscussionEventsGQL(discussions []pkggitlab.GQLDiscussion) []domain.DiscussionEvent {
	var events []domain.DiscussionEvent
	for _, d := range discussions {
		resolved := len(d.Notes.Nodes) > 0 && d.Notes.Nodes[0].Resolvable && d.Notes.Nodes[0].Resolved
		for _, note := range d.Notes.Nodes {
			if note.CreatedAt == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, note.CreatedAt)
			if err != nil {
				continue
			}
			events = append(events, noteEvents(note.Body, note.Author.Username, note.System, resolved, t)...)
		}
	}
	return events
}

// setLedgerApproverTimes dates mr's reviewers from the MR's approver ledger.
func setLedgerApproverTimes(mr *domain.MergeRequest, claims []domain.ApproverClaim) {
	since := domain.ApproversSince(claims)
	for i := range mr.Reviewers {
		mr.Reviewers[i].ApproverSince = since[mr.Reviewers[i].Username]
	}
}

// ledgerClaimsREST returns the approver-ledger entries among discussions.
func ledgerClaimsREST(discussions []*gl.Discussion) []domain.ApproverClaim {
	var claims []domain.ApproverClaim
	for _, d := range discussions {
		for _, n := range d.Notes {
			if n.System || n.CreatedAt == nil {
				continue
			}
			if c, ok := domain.ParseApproverClaim(n.Body); ok {
				c.ID, c.At = n.ID, *n.CreatedAt
				claims = append(claims, c)
			}
		}
	}
	return claims
}

// ledgerClaimsGQL is ledgerClaimsREST for the GraphQL read, which carries no note IDs.
func ledgerClaimsGQL(discussions []pkggitlab.GQLDiscussion) []domain.ApproverClaim {
	var claims []domain.ApproverClaim
	for _, d := range discussions {
		for _, n := range d.Notes.Nodes {
			at, err := time.Parse(time.RFC3339, n.CreatedAt)
			if n.System || err != nil {
				continue
			}
			if c, ok := domain.ParseApproverClaim(n.Body); ok {
				c.At = at
				claims = append(claims, c)
			}
		}
	}
	return claims
}

// threadState holds the resolution flags from the first note of a discussion thread.
type threadState struct {
	resolvable bool
	resolved   bool
}

// countOpenThreads counts threads that are resolvable but not yet resolved.
func countOpenThreads(threads []threadState) int {
	count := 0
	for _, t := range threads {
		if t.resolvable && !t.resolved {
			count++
		}
	}
	return count
}

func restThreadStates(discussions []*gl.Discussion) []threadState {
	states := make([]threadState, 0, len(discussions))
	for _, d := range discussions {
		if len(d.Notes) == 0 {
			continue
		}
		states = append(states, threadState{d.Notes[0].Resolvable, d.Notes[0].Resolved})
	}
	return states
}

func gqlThreadStates(discussions []pkggitlab.GQLDiscussion) []threadState {
	states := make([]threadState, 0, len(discussions))
	for _, d := range discussions {
		if len(d.Notes.Nodes) == 0 {
			continue
		}
		states = append(states, threadState{d.Notes.Nodes[0].Resolvable, d.Notes.Nodes[0].Resolved})
	}
	return states
}

// DeriveReviewerStates processes GitLab REST discussions chronologically and returns
// a ReviewerInfo slice for the active reviewers listed on the MR.
func DeriveReviewerStates(
	mr *gl.BasicMergeRequest,
	discussions []*gl.Discussion,
	approvals *gl.MergeRequestApprovals,
) []domain.ReviewerInfo {
	if len(mr.Reviewers) == 0 {
		return nil
	}
	approvedBy := make(map[string]bool, len(approvals.ApprovedBy))
	for _, a := range approvals.ApprovedBy {
		if a.User != nil {
			approvedBy[a.User.Username] = true
		}
	}
	refs := make([]domain.ReviewerInfo, len(mr.Reviewers))
	for i, r := range mr.Reviewers {
		refs[i] = domain.ReviewerInfo{Username: r.Username, Name: r.Name}
	}
	var mrCreatedAt time.Time
	if mr.CreatedAt != nil {
		mrCreatedAt = *mr.CreatedAt
	}
	return domain.DeriveReviewerInfos(refs, normalizeDiscussionEventsREST(discussions), approvedBy, mrCreatedAt)
}

// requestedReviewers returns the usernames a review-request note asks, leaving
// out those the same note removes ("requested review from @a and removed
// review request for @b"); nil for any other note.
func requestedReviewers(body string) []string {
	if !strings.HasPrefix(body, reviewRequestPrefix) {
		return nil
	}
	asked, _, _ := strings.Cut(body, reviewRemovalInfix)
	return mentionedUsernames(asked)
}

// mentionedUsernames returns every @username in body, in order.
func mentionedUsernames(body string) []string {
	var usernames []string
	for _, m := range mentionPattern.FindAllStringSubmatch(body, -1) {
		usernames = append(usernames, m[1])
	}
	return usernames
}

// approverRulesFromRESTRules returns the regular approval rules, with the
// first one named approversRuleName marked managed. A rule's approvers are its
// eligible approvers and its members the users added to it.
func approverRulesFromRESTRules(rules []*gl.MergeRequestApprovalRule) []domain.ApproverRule {
	var out []domain.ApproverRule
	for _, r := range rules {
		if r.RuleType != ruleTypeRegular {
			continue
		}
		ids := make(map[string]int64, len(r.Users)+len(r.EligibleApprovers))
		eligible := usernamesOfREST(r.EligibleApprovers, ids)
		members := usernamesOfREST(r.Users, ids)
		out = appendApproverRule(out, r.Name, int(r.ApprovalsRequired), eligible, members, ids)
	}
	return out
}

// usernamesOfREST returns the set of users' usernames, recording their IDs in ids.
func usernamesOfREST(users []*gl.BasicUser, ids map[string]int64) map[string]bool {
	set := make(map[string]bool, len(users))
	for _, u := range users {
		set[u.Username] = true
		if u.ID != 0 {
			ids[u.Username] = u.ID
		}
	}
	return set
}

// approverRulesFromGQLRules is approverRulesFromRESTRules for GraphQL rules.
func approverRulesFromGQLRules(rules []pkggitlab.GQLApprovalRule) []domain.ApproverRule {
	var out []domain.ApproverRule
	for _, r := range rules {
		if r.Type != gqlRuleTypeRegular {
			continue
		}
		out = appendApproverRule(out, r.Name, r.ApprovalsRequired,
			usernamesOfGQL(r.EligibleApprovers), usernamesOfGQL(r.Users.Nodes), nil)
	}
	return out
}

// usernamesOfGQL returns the set of users' usernames.
func usernamesOfGQL(users []pkggitlab.GQLUser) map[string]bool {
	set := make(map[string]bool, len(users))
	for _, u := range users {
		set[u.Username] = true
	}
	return set
}

// appendApproverRule appends the rule name needing required approvals, with
// its eligible approvers, its members and their user IDs when the read
// carries them, to rules. Only the first regular rule named approversRuleName
// is managed: it is the one SaveApprovers writes. Callers pass regular rules
// only.
func appendApproverRule(
	rules []domain.ApproverRule, name string, required int, eligible, members map[string]bool,
	ids map[string]int64,
) []domain.ApproverRule {
	managed := name == approversRuleName
	for _, r := range rules {
		if r.Managed {
			managed = false
		}
	}
	if len(ids) == 0 {
		ids = nil
	}
	return append(rules, domain.ApproverRule{
		Name: name, Approvers: sortedUsernames(eligible), Members: sortedUsernames(members),
		ApprovalsRequired: required, UserIDs: ids, Managed: managed,
	})
}

// sortedUsernames returns the set's members sorted, for a deterministic
// domain.MergeRequest.Approvers slice.
func sortedUsernames(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	usernames := make([]string, 0, len(set))
	for u := range set {
		usernames = append(usernames, u)
	}
	sort.Strings(usernames)
	return usernames
}

// MapMR converts raw GitLab API responses into a domain.MergeRequest.
func MapMR(
	mr *gl.BasicMergeRequest,
	discussions []*gl.Discussion,
	approvals *gl.MergeRequestApprovals,
	approvalRules []*gl.MergeRequestApprovalRule,
) domain.MergeRequest {
	approvedBy := make(map[string]bool, len(approvals.ApprovedBy))
	for _, a := range approvals.ApprovedBy {
		if a.User != nil {
			approvedBy[a.User.Username] = true
		}
	}
	var mrCreatedAt time.Time
	if mr.CreatedAt != nil {
		mrCreatedAt = *mr.CreatedAt
	}
	var mrUpdatedAt time.Time
	if mr.UpdatedAt != nil {
		mrUpdatedAt = *mr.UpdatedAt
	}
	refs := make([]domain.ReviewerInfo, len(mr.Reviewers))
	for i, r := range mr.Reviewers {
		refs[i] = domain.ReviewerInfo{Username: r.Username, Name: r.Name}
	}
	events := normalizeDiscussionEventsREST(discussions)
	reviewers := domain.DeriveReviewerInfos(refs, events, approvedBy, mrCreatedAt)
	openThreads := countOpenThreads(restThreadStates(discussions))

	domainMR := domain.MergeRequest{
		ID:             int(mr.ID),
		IID:            int(mr.IID),
		ProjectID:      int(mr.ProjectID),
		Title:          mr.Title,
		WebURL:         mr.WebURL,
		SourceBranch:   mr.SourceBranch,
		TargetBranch:   mr.TargetBranch,
		ProjectPath:    projectPathFromRef(mr.References),
		HeadSHA:        mr.SHA,
		Reviewers:      reviewers,
		CreatedAt:      mrCreatedAt,
		UpdatedAt:      mrUpdatedAt,
		OpenThreads:    openThreads,
		RoundTripCount: domain.CountRoundTrips(events),
		Participants:   domain.DeriveParticipants(events, approvedBy),
	}
	if mr.Author != nil {
		domainMR.Author = mr.Author.Username
		domainMR.AuthorName = mr.Author.Name
	}
	domainMR.ApplyApproverRules(approverRulesFromRESTRules(approvalRules))
	if mr.Assignee != nil {
		domainMR.Assignee = mr.Assignee.Username
		domainMR.AssigneeName = mr.Assignee.Name
	} else if len(mr.Assignees) > 0 {
		domainMR.Assignee = mr.Assignees[0].Username
		domainMR.AssigneeName = mr.Assignees[0].Name
	}

	domainMR.DetailedMergeStatus = mr.DetailedMergeStatus
	domainMR.Phase = domain.ClassifyPhase(
		mr.Draft, mr.DetailedMergeStatus == detailedMergeStatusMergeable, domainMR.Reviewers)
	draftSince, readySince := domain.DraftTimes(events, mrCreatedAt)
	domainMR.SetDraftTimes(mr.Draft, draftSince, readySince)
	setLedgerApproverTimes(&domainMR, ledgerClaimsREST(discussions))
	domainMR.DeriveTimes()

	return domainMR
}

// MapDiscussionsToThreads converts raw GitLab discussions into domain threads,
// filtering out system-only threads.
func MapDiscussionsToThreads(discussions []*gl.Discussion) []domain.Thread {
	threads := make([]domain.Thread, 0, len(discussions))
	for _, d := range discussions {
		var notes []domain.DiscussionNote
		allSystem := true
		for _, n := range d.Notes {
			if !n.System {
				allSystem = false
			}
			var t time.Time
			if n.CreatedAt != nil {
				t = *n.CreatedAt
			}
			notes = append(notes, domain.DiscussionNote{
				Author:    n.Author.Name,
				Body:      n.Body,
				CreatedAt: t,
				System:    n.System,
			})
		}
		if allSystem || len(notes) == 0 {
			continue
		}
		resolved := false
		if len(d.Notes) > 0 {
			resolved = d.Notes[0].Resolved
		}
		threads = append(threads, domain.Thread{Notes: notes, Resolved: resolved})
	}
	return threads
}

func projectPathFromRef(refs *gl.IssueReferences) string {
	if refs == nil {
		return ""
	}
	full := refs.Full
	if i := strings.LastIndex(full, "!"); i > 0 {
		return full[:i]
	}
	return ""
}

// reportedStates maps each reviewer's GitLab review state onto the domain
// states it can express. APPROVED and UNAPPROVED are left out: the approval set
// is the authority on approvals.
func reportedStates(reviewers []pkggitlab.GQLReviewer) map[string]domain.ReviewerState {
	out := make(map[string]domain.ReviewerState, len(reviewers))
	for _, r := range reviewers {
		if r.MergeRequestInteraction == nil {
			continue
		}
		switch r.MergeRequestInteraction.ReviewState {
		case "UNREVIEWED", "REVIEW_STARTED":
			out[r.Username] = domain.ReviewerNotStarted
		case "REVIEWED":
			out[r.Username] = domain.ReviewerCommented
		case "REQUESTED_CHANGES":
			out[r.Username] = domain.ReviewerRequestedChanges
		}
	}
	return out
}

// MapMRFromGraphQL converts a GitLab GraphQL MR response into a domain.MergeRequest.
// If the MR's discussions overflowed (hasNextPage=true) the caller should have already
// logged a warning; this function uses whatever data was returned.
func MapMRFromGraphQL(mr pkggitlab.GQLMergeRequest) domain.MergeRequest {
	approvedBy := make(map[string]bool, len(mr.ApprovedBy.Nodes))
	for _, u := range mr.ApprovedBy.Nodes {
		approvedBy[u.Username] = true
	}
	refs := make([]domain.ReviewerInfo, len(mr.Reviewers.Nodes))
	for i, r := range mr.Reviewers.Nodes {
		refs[i] = domain.ReviewerInfo{Username: r.Username, Name: r.Name}
	}
	createdAt, _ := time.Parse(time.RFC3339, mr.CreatedAt) //nolint:errcheck
	updatedAt, _ := time.Parse(time.RFC3339, mr.UpdatedAt) //nolint:errcheck

	events := normalizeDiscussionEventsGQL(mr.Discussions.Nodes)
	reviewers := domain.ApplyReportedStates(
		domain.DeriveReviewerInfos(refs, events, approvedBy, createdAt), reportedStates(mr.Reviewers.Nodes))
	openThreads := countOpenThreads(gqlThreadStates(mr.Discussions.Nodes))

	domainMR := domain.MergeRequest{
		ID:             parseGIDNumericSafe(mr.ID),
		IID:            parseIIDSafe(mr.IID),
		ProjectID:      parseGIDNumericSafe(mr.Project.ID),
		Title:          mr.Title,
		WebURL:         mr.WebURL,
		SourceBranch:   mr.SourceBranch,
		TargetBranch:   mr.TargetBranch,
		Author:         mr.Author.Username,
		AuthorName:     mr.Author.Name,
		ProjectPath:    mr.Project.FullPath,
		HeadSHA:        mr.DiffHeadSHA,
		Reviewers:      reviewers,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		OpenThreads:    openThreads,
		RoundTripCount: domain.CountRoundTrips(events),
		Participants:   domain.DeriveParticipants(events, approvedBy),
	}
	domainMR.ApplyApproverRules(approverRulesFromGQLRules(mr.ApprovalState.Rules))
	if mr.MergedAt != "" {
		domainMR.MergedAt, _ = time.Parse(time.RFC3339, mr.MergedAt) //nolint:errcheck
	}
	if len(mr.Assignees.Nodes) > 0 {
		domainMR.Assignee = mr.Assignees.Nodes[0].Username
		domainMR.AssigneeName = mr.Assignees.Nodes[0].Name
	}

	domainMR.DetailedMergeStatus = strings.ToLower(mr.DetailedMergeStatus)
	isMergeable := domainMR.DetailedMergeStatus == detailedMergeStatusMergeable
	domainMR.Phase = domain.ClassifyPhase(mr.Draft, isMergeable, domainMR.Reviewers)
	draftSince, readySince := domain.DraftTimes(events, createdAt)
	domainMR.SetDraftTimes(mr.Draft, draftSince, readySince)
	setLedgerApproverTimes(&domainMR, ledgerClaimsGQL(mr.Discussions.Nodes))
	domainMR.DeriveTimes()

	return domainMR
}

// MergeMRFromGraphQL builds the domain.MergeRequest for a phase-1 GraphQL MR
// that diffGQLStage judged unchanged (updatedAt matched the previous snapshot
// and the live approvedBy set matched the cache), per docs/adr/0005 "What the
// cache is allowed to answer for": the cached MR answers only for the
// discussion-derived fields (Reviewers, OpenThreads, RoundTripCount,
// Participants, draft toggle times) — no
// discussions were fetched, so there is no fresher data for them. Every other
// field is phase-1's freshly-fetched value, including DetailedMergeStatus,
// which is not covered by updatedAt and can silently change (mergeable ->
// conflict) without a discussions fetch. IsApprover and Approvers are
// recomputed from phase-1's always-fresh approvalState.rules — that resolver
// deliberately isn't cached (see the ADR) — but reviewer State and the
// recorded times come from cached: GitLab does not reliably bump updatedAt on
// every discussion-affecting event (approvals notably do not move it), so
// diffGQLStage cross-checks approvedBy independently before calling this;
// that combination is what makes reusing the cached reviewer state safe here.
// Phase, WaitingSince, and ReadyToMergeSince are re-derived from the merged
// result so a changed DetailedMergeStatus still moves the MR between board
// columns.
func MergeMRFromGraphQL(mr pkggitlab.GQLMergeRequest, cached domain.MergeRequest) domain.MergeRequest {
	createdAt, _ := time.Parse(time.RFC3339, mr.CreatedAt) //nolint:errcheck
	updatedAt, _ := time.Parse(time.RFC3339, mr.UpdatedAt) //nolint:errcheck

	reviewers := domain.ApplyReportedStates(
		append([]domain.ReviewerInfo(nil), cached.Reviewers...), reportedStates(mr.Reviewers.Nodes))

	domainMR := domain.MergeRequest{
		ID:             parseGIDNumericSafe(mr.ID),
		IID:            parseIIDSafe(mr.IID),
		ProjectID:      parseGIDNumericSafe(mr.Project.ID),
		Title:          mr.Title,
		WebURL:         mr.WebURL,
		SourceBranch:   mr.SourceBranch,
		TargetBranch:   mr.TargetBranch,
		Author:         mr.Author.Username,
		AuthorName:     mr.Author.Name,
		ProjectPath:    mr.Project.FullPath,
		HeadSHA:        mr.DiffHeadSHA,
		Reviewers:      reviewers,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
		OpenThreads:    cached.OpenThreads,
		RoundTripCount: cached.RoundTripCount,
		Participants:   append([]domain.Participant(nil), cached.Participants...),
	}
	domainMR.ApplyApproverRules(approverRulesFromGQLRules(mr.ApprovalState.Rules))
	if len(mr.Assignees.Nodes) > 0 {
		domainMR.Assignee = mr.Assignees.Nodes[0].Username
		domainMR.AssigneeName = mr.Assignees.Nodes[0].Name
	}

	domainMR.DetailedMergeStatus = strings.ToLower(mr.DetailedMergeStatus)
	isMergeable := domainMR.DetailedMergeStatus == detailedMergeStatusMergeable
	domainMR.Phase = domain.ClassifyPhase(mr.Draft, isMergeable, domainMR.Reviewers)
	domainMR.SetDraftTimes(mr.Draft, cached.DraftSince, cached.NonDraftSince)
	domainMR.DeriveTimes()

	return domainMR
}

// gqlMRKey extracts the domain.MRKey (via the mrKey alias) identifying a
// phase-1 GraphQL MR, for diffing against a previous snapshot.
func gqlMRKey(mr pkggitlab.GQLMergeRequest) mrKey {
	return mrKey{ProjectID: parseGIDNumericSafe(mr.Project.ID), IID: parseIIDSafe(mr.IID)}
}

// parseGIDNumericSafe extracts the trailing numeric ID from a GitLab global ID
// like "gid://gitlab/MergeRequest/456". Returns 0 on failure.
func parseGIDNumericSafe(gid string) int {
	i := strings.LastIndex(gid, "/")
	if i < 0 {
		return 0
	}
	n, _ := strconv.Atoi(gid[i+1:]) //nolint:errcheck
	return n
}

// parseIIDSafe converts a GitLab GraphQL IID string (e.g. "42") to int.
func parseIIDSafe(iid string) int {
	n, _ := strconv.Atoi(iid) //nolint:errcheck
	return n
}
