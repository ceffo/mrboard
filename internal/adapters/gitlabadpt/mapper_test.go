package gitlabadpt

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/ceffo/mrboard/internal/domain"
	pkggitlab "github.com/ceffo/mrboard/pkg/gitlab"
)

func ptr[T any](v T) *T { return &v }

var (
	t0 = time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	t1 = t0.Add(1 * time.Hour)
	t2 = t0.Add(2 * time.Hour)
	t3 = t0.Add(3 * time.Hour)
)

// Shared test reviewer/author identities, reused across mapper_test.go,
// merge_test.go, and gitlabadpt_test.go.
const (
	testUserAlice     = "alice"
	testUserAliceName = "Alice"
	testUserBob       = "bob"
	testUserCarol     = "carol"
	testUserBobName   = "Bob"
	testUserPriya     = "priya"
	testRepoRule      = "orekit-stelar"
	testRuleLeads     = "leads"
	testRuleTeam      = "team"
)

func basicUser(username, name string) *gl.BasicUser {
	return &gl.BasicUser{Username: username, Name: name}
}

func systemNote(body string, at time.Time) *gl.Note {
	return &gl.Note{
		System:    true,
		Body:      body,
		CreatedAt: ptr(at),
		Author:    gl.NoteAuthor{},
	}
}

func userNote(username string, at time.Time) *gl.Note {
	n := &gl.Note{
		System:    false,
		Body:      "some comment",
		CreatedAt: ptr(at),
	}
	n.Author.Username = username
	return n
}

func discussion(notes ...*gl.Note) *gl.Discussion {
	return &gl.Discussion{Notes: notes}
}

func resolvedDiscussion(notes ...*gl.Note) *gl.Discussion {
	if len(notes) > 0 {
		notes[0].Resolvable = true
		notes[0].Resolved = true
	}
	return &gl.Discussion{Notes: notes}
}

func approvals(usernames ...string) *gl.MergeRequestApprovals {
	var approved []*gl.MergeRequestApproverUser
	for _, u := range usernames {
		approved = append(approved, &gl.MergeRequestApproverUser{
			User: basicUser(u, u),
		})
	}
	return &gl.MergeRequestApprovals{
		ApprovedBy:        approved,
		ApprovalsRequired: int64(len(usernames)),
		ApprovalsLeft:     0,
	}
}

func mr(reviewers ...*gl.BasicUser) *gl.BasicMergeRequest {
	return &gl.BasicMergeRequest{
		ID:        1,
		IID:       1,
		ProjectID: 10,
		Title:     "Test MR",
		Reviewers: reviewers,
		CreatedAt: ptr(t0),
		Author:    basicUser("author", "Author"),
	}
}

func TestDeriveReviewerStates_NotStarted(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	result := DeriveReviewerStates(m, nil, approvals())

	require.Len(t, result, 1, "want 1 reviewer (not-started included)")
	assert.Equal(t, domain.ReviewerNotStarted, result[0].State)
}

func TestDeriveReviewerStates_NewlyAssignedNoComment(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(systemNote("requested review from @alice", t1)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	assert.Equal(t, domain.ReviewerNotStarted, result[0].State)
}

func TestDeriveReviewerStates_Commented(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(systemNote("requested review from @alice", t1)),
		discussion(userNote(testUserAlice, t2)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	assert.Equal(t, domain.ReviewerCommented, result[0].State)
}

func TestDeriveReviewerStates_ReReviewRequested(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(userNote(testUserAlice, t1)),
		discussion(systemNote("requested review from @alice", t2)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	assert.Equal(t, domain.ReviewerReReviewRequested, result[0].State)
}

func TestDeriveReviewerStates_Approved(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(userNote(testUserAlice, t1)),
	}

	result := DeriveReviewerStates(m, discussions, approvals(testUserAlice))

	assert.Equal(t, domain.ReviewerApproved, result[0].State)
}

func TestDeriveReviewerStates_MultipleReviewers(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName))
	discussions := []*gl.Discussion{
		discussion(systemNote("requested review from @alice", t1)),
		discussion(userNote(testUserAlice, t2)),
		discussion(userNote(testUserBob, t1)),
		discussion(systemNote("requested review from @bob", t3)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	stateFor := func(username string) domain.ReviewerState {
		for _, r := range result {
			if r.Username == username {
				return r.State
			}
		}
		require.Failf(t, "reviewer %q not found", username)
		return domain.ReviewerNotStarted
	}

	assert.Equal(t, domain.ReviewerCommented, stateFor(testUserAlice), testUserAlice)
	assert.Equal(t, domain.ReviewerReReviewRequested, stateFor(testUserBob), testUserBob)
}

func TestDeriveReviewerStates_NonReviewerNotesIgnored(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(userNote("not-a-reviewer", t1)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	require.Len(t, result, 1, "want 1 reviewer (alice not-started, included)")
	assert.Equal(t, domain.ReviewerNotStarted, result[0].State)
}

func TestDeriveReviewerStates_ResolvedThreadNotCommented(t *testing.T) {
	// Reviewer left a comment, but the thread was resolved by the author.
	// Should NOT stay in ReviewerCommented — that would wrongly put the MR
	// in NeedsAuthorAction even though there's nothing left to address.
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		resolvedDiscussion(userNote(testUserAlice, t1)),
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	assert.Equal(t, domain.ReviewerNotStarted, result[0].State, "thread resolved")
}

func TestDeriveReviewerStates_UnresolvedThreadStillCommented(t *testing.T) {
	// Reviewer has one resolved thread and one open thread — still Commented.
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		resolvedDiscussion(userNote(testUserAlice, t1)),
		discussion(userNote(testUserAlice, t2)), // unresolved
	}

	result := DeriveReviewerStates(m, discussions, approvals())

	assert.Equal(t, domain.ReviewerCommented, result[0].State, "unresolved thread remains")
}

func TestDeriveReviewerStates_NoReviewers(t *testing.T) {
	m := mr()
	result := DeriveReviewerStates(m, nil, approvals())
	assert.Nil(t, result, "want nil for no reviewers")
}

func TestMapMR_RoundTripCount(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		discussion(systemNote("requested review from @alice", t1)),
		discussion(userNote(testUserAlice, t2)),
		discussion(systemNote("requested review from @alice", t3)),
	}
	result := MapMR(m, discussions, approvals(), nil)
	assert.Equal(t, 1, result.RoundTripCount, "the first request is the assignment")
}

// approvalRule is a regular rule that needs every one of usernames to approve.
func approvalRule(name string, usernames ...string) *gl.MergeRequestApprovalRule {
	return approvalRuleNeeding(name, len(usernames), usernames...)
}

// approvalRuleNeeding is a regular rule that needs required approvals from usernames.
func approvalRuleNeeding(name string, required int, usernames ...string) *gl.MergeRequestApprovalRule {
	eligible := make([]*gl.BasicUser, len(usernames))
	for i, u := range usernames {
		eligible[i] = basicUser(u, u)
	}
	return &gl.MergeRequestApprovalRule{
		Name: name, RuleType: ruleTypeRegular, ApprovalsRequired: int64(required), EligibleApprovers: eligible,
	}
}

func TestMapMR_IsApprover_InApproversRule(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName))
	rules := []*gl.MergeRequestApprovalRule{approvalRule("Approvers", testUserAlice)}
	result := MapMR(m, nil, approvals(), rules)
	for _, r := range result.Reviewers {
		if r.Username == testUserAlice {
			assert.True(t, r.IsApprover, "alice should be IsApprover=true")
		}
		if r.Username == testUserBob {
			assert.False(t, r.IsApprover, "bob should be IsApprover=false")
		}
	}
}

func TestMapMR_IsApprover_NoApproversRule(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	result := MapMR(m, nil, approvals(), nil)
	for _, r := range result.Reviewers {
		assert.False(t, r.IsApprover, "want IsApprover=false when no Approvers rule, got true for %s", r.Username)
	}
}

func TestMapMR_Approvers_IncludesNonReviewerEligibleApprovers(t *testing.T) {
	// carol is eligible to approve per the rule but hasn't been added as a
	// reviewer yet — Approvers must still include her, unlike IsApprover
	// which only flags entries already present in Reviewers.
	m := mr(basicUser(testUserAlice, testUserAliceName))
	rules := []*gl.MergeRequestApprovalRule{approvalRule("Approvers", testUserAlice, testUserCarol)}
	result := MapMR(m, nil, approvals(), rules)
	assert.ElementsMatch(t, []string{testUserAlice, testUserCarol}, result.Approvers)
}

func TestMapMR_DetailedMergeStatus_Stored(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	m.DetailedMergeStatus = detailedMergeStatusMergeable
	result := MapMR(m, nil, approvals(), nil)
	assert.Equal(t, detailedMergeStatusMergeable, result.DetailedMergeStatus,
		"want DetailedMergeStatus stored on domain MR")
}

func TestMapMR_DetailedMergeStatus_Stored_NonMergeable(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	m.DetailedMergeStatus = "ci_must_pass"
	result := MapMR(m, nil, approvals(), nil)
	assert.Equal(t, "ci_must_pass", result.DetailedMergeStatus, "want DetailedMergeStatus=ci_must_pass stored")
}

func TestMapMRFromGraphQL_DetailedMergeStatus_NormalizedToLowercase(t *testing.T) {
	mr := pkggitlab.GQLMergeRequest{}
	mr.DetailedMergeStatus = "MERGEABLE"
	result := MapMRFromGraphQL(mr)
	assert.Equal(t, detailedMergeStatusMergeable, result.DetailedMergeStatus, "want DetailedMergeStatus normalized")
}

func TestMapMRFromGraphQL_DetailedMergeStatus_NonMergeable_Normalized(t *testing.T) {
	mr := pkggitlab.GQLMergeRequest{}
	mr.DetailedMergeStatus = "CI_MUST_PASS"
	result := MapMRFromGraphQL(mr)
	const wantStatus = "ci_must_pass"
	assert.Equal(t, wantStatus, result.DetailedMergeStatus, "want DetailedMergeStatus normalized")
}

func TestMapMR_SourceTargetBranch_Stored(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	m.SourceBranch = "feature/foo"
	m.TargetBranch = "main"
	result := MapMR(m, nil, approvals(), nil)
	assert.Equal(t, "feature/foo", result.SourceBranch, "want SourceBranch stored on domain MR")
	assert.Equal(t, "main", result.TargetBranch, "want TargetBranch stored on domain MR")
}

func TestMapMRFromGraphQL_SourceTargetBranch_Stored(t *testing.T) {
	mr := pkggitlab.GQLMergeRequest{}
	mr.SourceBranch = "feature/foo"
	mr.TargetBranch = "main"
	result := MapMRFromGraphQL(mr)
	assert.Equal(t, "feature/foo", result.SourceBranch, "want SourceBranch stored on domain MR")
	assert.Equal(t, "main", result.TargetBranch, "want TargetBranch stored on domain MR")
}

func TestMapMR_UpdatedAt_Stored(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	m.UpdatedAt = ptr(t1)
	result := MapMR(m, nil, approvals(), nil)
	assert.True(t, t1.Equal(result.UpdatedAt), "want UpdatedAt stored on domain MR")
}

func TestMapMRFromGraphQL_UpdatedAt_Stored(t *testing.T) {
	mr := pkggitlab.GQLMergeRequest{}
	mr.UpdatedAt = t1.Format(time.RFC3339)
	result := MapMRFromGraphQL(mr)
	assert.True(t, t1.Equal(result.UpdatedAt), "want UpdatedAt parsed and stored on domain MR")
}

func TestMapMR_PhaseReadyToMerge_WhenAllApproversApproved(t *testing.T) {
	// alice is in the Approvers rule and has approved
	m := mr(basicUser(testUserAlice, testUserAliceName))
	rules := []*gl.MergeRequestApprovalRule{approvalRule("Approvers", testUserAlice)}
	result := MapMR(m, nil, approvals(testUserAlice), rules)
	assert.Equal(t, domain.PhaseReadyToMerge, result.Phase, "want PhaseReadyToMerge when all approvers approved")
}

func TestRequestedReviewers(t *testing.T) {
	cases := []struct {
		body string
		want []string
	}{
		{"requested review from @alice", []string{testUserAlice}},
		{"requested review from @bob.smith", []string{"bob.smith"}},
		{"requested review from @alice and @bob", []string{testUserAlice, testUserBob}},
		{"requested review from @alice, @bob, and @carol", []string{testUserAlice, testUserBob, testUserCarol}},
		{"requested review from @alice and removed review request for @bob and @carol", []string{testUserAlice}},
		{"removed review request for @alice", nil},
		{"assigned to @alice", nil},
		{"", nil},
		{"requested review from @", nil},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, requestedReviewers(tc.body), "body=%q", tc.body)
	}
}

func TestSystemNoteEvents(t *testing.T) {
	cases := []struct {
		body string
		kind domain.DiscussionEventKind
		who  []string
	}{
		{"approved this merge request", domain.KindApproval, []string{testUserAlice}},
		{"unapproved this merge request", domain.KindApprovalRevoked, []string{testUserAlice}},
		{
			"reset approvals from @bob and @carol by pushing to the branch",
			domain.KindApprovalRevoked,
			[]string{testUserBob, testUserCarol},
		},
		{"left review comments", domain.KindReviewSubmitted, []string{testUserAlice}},
		{"requested changes", domain.KindReviewSubmitted, []string{testUserAlice}},
		{"marked this merge request as **draft** from abc123", domain.KindMarkedDraft, []string{testUserAlice}},
		{"marked this merge request as **ready**", domain.KindMarkedReady, []string{testUserAlice}},
		{"changed the description", 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.body, func(t *testing.T) {
			var want []domain.DiscussionEvent
			for _, u := range tc.who {
				want = append(want, domain.DiscussionEvent{AuthorUsername: u, Timestamp: t1, Kind: tc.kind})
			}
			assert.Equal(t, want, systemNoteEvents(tc.body, testUserAlice, t1))
		})
	}
}

func TestMapMR_ApproverLedgerNoteIsNotAComment(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	ledger := userNote(testUserAlice, t2)
	ledger.Body = domain.FormatApproverClaim(domain.ApproverClaim{Approvers: []string{testUserAlice}})

	got := MapMR(m, []*gl.Discussion{discussion(ledger)}, approvals(), nil)

	require.Len(t, got.Reviewers, 1)
	assert.Equal(t, domain.ReviewerNotStarted, got.Reviewers[0].State)
	assert.Empty(t, got.Participants)
}

func TestMapMR_Approvers_UnionsEveryRuleRegardlessOfName(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName))
	rules := []*gl.MergeRequestApprovalRule{
		approvalRule("Backend approvers", testUserAlice),
		approvalRule("Security", testUserAlice, testUserCarol),
		approvalRule("Any approver"),
	}
	result := MapMR(m, nil, approvals(), rules)
	assert.ElementsMatch(t, []string{testUserAlice, testUserCarol}, result.Approvers)
	for _, r := range result.Reviewers {
		assert.Equal(t, r.Username == testUserAlice, r.IsApprover, "IsApprover for %s", r.Username)
	}
}

func TestMapMR_Approvers_IgnoresSystemManagedRules(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName))
	codeOwners := approvalRule("*", testUserBob, testUserCarol)
	codeOwners.RuleType = "code_owner"
	rules := []*gl.MergeRequestApprovalRule{approvalRule("Approvers", testUserAlice), codeOwners}
	result := MapMR(m, nil, approvals(), rules)
	assert.Equal(t, []string{testUserAlice}, result.Approvers)
	for _, r := range result.Reviewers {
		assert.Equal(t, r.Username == testUserAlice, r.IsApprover, "IsApprover for %s", r.Username)
	}
}

func TestMapMRFromGraphQL_Approvers_IgnoresSystemManagedRules(t *testing.T) {
	codeOwners := pkggitlab.GQLApprovalRule{
		Name:              "*",
		Type:              "CODE_OWNER",
		EligibleApprovers: []pkggitlab.GQLUser{{Username: testUserCarol}},
	}
	anyApprover := pkggitlab.GQLApprovalRule{Name: "All Members", Type: "ANY_APPROVER"}
	regular := pkggitlab.GQLApprovalRule{
		Name:              "approvers",
		Type:              gqlRuleTypeRegular,
		EligibleApprovers: []pkggitlab.GQLUser{{Username: testUserAlice}},
	}
	regular.ApprovalsRequired = 1
	codeOwners.ApprovalsRequired = 1
	mr := pkggitlab.GQLMergeRequest{}
	mr.ApprovalState.Rules = []pkggitlab.GQLApprovalRule{codeOwners, anyApprover, regular}
	assert.Equal(t, []string{testUserAlice}, MapMRFromGraphQL(mr).Approvers)
}

func TestMapMR_ApproverRules_MarksOnlyTheManagedRule(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	codeOwners := approvalRule("*", testUserBob)
	codeOwners.RuleType = "code_owner"
	rules := []*gl.MergeRequestApprovalRule{
		approvalRule(testRepoRule, testUserCarol, testUserAlice),
		approvalRule(approversRuleName, testUserBob),
		codeOwners,
	}
	result := MapMR(m, nil, approvals(), rules)
	assert.Equal(t, []domain.ApproverRule{
		{Name: testRepoRule, Approvers: []string{testUserAlice, testUserCarol}, ApprovalsRequired: 2},
		{Name: approversRuleName, Approvers: []string{testUserBob}, ApprovalsRequired: 1, Managed: true},
	}, result.ApproverRules)
	assert.Equal(t, []string{testUserBob}, result.ManagedApprovers())
	assert.Equal(t, map[string][]string{testUserAlice: {testRepoRule}, testUserCarol: {testRepoRule}},
		result.LockedApprovers())
}

func TestMergeMRFromGraphQL_ApproverRules_FromFreshRules(t *testing.T) {
	mr := pkggitlab.GQLMergeRequest{}
	mr.ApprovalState.Rules = []pkggitlab.GQLApprovalRule{
		gqlApprovalRule(testRepoRule, testUserCarol),
		gqlApprovalRule(approversRuleName, testUserAlice),
	}
	result := MergeMRFromGraphQL(mr, domain.MergeRequest{})
	assert.Equal(t, []domain.ApproverRule{
		{Name: testRepoRule, Approvers: []string{testUserCarol}, ApprovalsRequired: 1},
		{Name: approversRuleName, Approvers: []string{testUserAlice}, ApprovalsRequired: 1, Managed: true},
	}, result.ApproverRules)
}

func TestMapMR_ApproverRules_CarriesManagedMemberIDs(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	managed := approvalRule(approversRuleName, testUserBob)
	managed.EligibleApprovers[0].ID = 42
	result := MapMR(m, nil, approvals(), []*gl.MergeRequestApprovalRule{managed})
	assert.Equal(t, map[string]int64{testUserBob: 42}, result.ManagedApproverIDs())
}

// requiredApproverCases are the rule sets the required-approver definition is
// tested against, keyed by the reviewers alice, bob and carol.
var requiredApproverCases = []struct {
	name  string
	rules []testRule
	want  []string
}{
	{
		"every member required",
		[]testRule{{testRuleLeads, 2, []string{testUserAlice, testUserBob}}},
		[]string{testUserAlice, testUserBob},
	},
	{"one of several required", []testRule{{testRuleTeam, 1, []string{testUserAlice, testUserBob, testUserCarol}}}, nil},
	{
		"more required than members",
		[]testRule{{testRuleTeam, 3, []string{testUserAlice, testUserBob}}},
		[]string{testUserAlice, testUserBob},
	},
	{"no approval required", []testRule{{testRuleTeam, 0, []string{testUserAlice}}}, nil},
	{
		"member of a required and an optional rule",
		[]testRule{{testRuleLeads, 1, []string{testUserAlice}}, {testRuleTeam, 1, []string{testUserAlice, testUserBob}}},
		[]string{testUserAlice},
	},
	{
		"several rules",
		[]testRule{
			{testRuleLeads, 1, []string{testUserAlice}},
			{"security", 1, []string{testUserCarol}},
			{testRuleTeam, 1, []string{testUserBob, testUserCarol}},
		},
		[]string{testUserAlice, testUserCarol},
	},
}

type testRule struct {
	name     string
	required int
	members  []string
}

func (r testRule) rest() *gl.MergeRequestApprovalRule {
	return approvalRuleNeeding(r.name, r.required, r.members...)
}

func (r testRule) gql() pkggitlab.GQLApprovalRule {
	rule := gqlApprovalRule(r.name, r.members...)
	rule.ApprovalsRequired = r.required
	return rule
}

// assertRequiredApprovers checks mr's Approvers and the IsApprover flags of
// its reviewers alice, bob and carol against want.
func assertRequiredApprovers(t *testing.T, want []string, mr domain.MergeRequest) {
	t.Helper()
	assert.Equal(t, want, mr.Approvers)
	require.Len(t, mr.Reviewers, 3)
	for _, r := range mr.Reviewers {
		assert.Equal(t, slices.Contains(want, r.Username), r.IsApprover, "IsApprover for %s", r.Username)
	}
}

func TestMapMR_RequiredApprovers(t *testing.T) {
	for _, tc := range requiredApproverCases {
		t.Run(tc.name, func(t *testing.T) {
			m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName),
				basicUser(testUserCarol, testUserCarol))
			var rules []*gl.MergeRequestApprovalRule
			for _, r := range tc.rules {
				rules = append(rules, r.rest())
			}
			assertRequiredApprovers(t, tc.want, MapMR(m, nil, approvals(), rules))
		})
	}
}

func gqlMRWithRules(rules []testRule) pkggitlab.GQLMergeRequest {
	mr := pkggitlab.GQLMergeRequest{}
	for _, u := range []string{testUserAlice, testUserBob, testUserCarol} {
		mr.Reviewers.Nodes = append(mr.Reviewers.Nodes, gqlReviewer(u, u))
	}
	for _, r := range rules {
		mr.ApprovalState.Rules = append(mr.ApprovalState.Rules, r.gql())
	}
	return mr
}

// TestMapMRFromGraphQL_RequiredApprovers covers the fat and thin open-MR reads
// and the merged-MR read, which all map through MapMRFromGraphQL.
func TestMapMRFromGraphQL_RequiredApprovers(t *testing.T) {
	for _, tc := range requiredApproverCases {
		t.Run(tc.name, func(t *testing.T) {
			assertRequiredApprovers(t, tc.want, MapMRFromGraphQL(gqlMRWithRules(tc.rules)))
		})
	}
}

func TestMergeMRFromGraphQL_RequiredApprovers(t *testing.T) {
	for _, tc := range requiredApproverCases {
		t.Run(tc.name, func(t *testing.T) {
			cached := domain.MergeRequest{Reviewers: []domain.ReviewerInfo{
				{Username: testUserAlice, IsApprover: true},
				{Username: testUserBob, IsApprover: true},
				{Username: testUserCarol, IsApprover: true},
			}}
			assertRequiredApprovers(t, tc.want, MergeMRFromGraphQL(gqlMRWithRules(tc.rules), cached))
		})
	}
}

// restAndGQLWithAuthor maps one rule, needing required approvals from
// eligible, through REST and GraphQL for an MR priya wrote. Every eligible
// approver except priya is a reviewer.
func restAndGQLWithAuthor(required int, eligible ...string) (rest, gql domain.MergeRequest) {
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName),
		basicUser(testUserCarol, testUserCarol))
	m.Author = basicUser(testUserPriya, testUserPriya)
	rest = MapMR(m, nil, approvals(),
		[]*gl.MergeRequestApprovalRule{approvalRuleNeeding(testRuleTeam, required, eligible...)})

	g := gqlMRWithRules([]testRule{{testRuleTeam, required, eligible}})
	g.Author = pkggitlab.GQLUser{Username: testUserPriya}
	return rest, MapMRFromGraphQL(g)
}

// When the project prevents author approval, GitLab leaves priya out of both
// reads' eligible approvers; the rule needs more approvals than remain, so
// every remaining one is required.
func TestRequiredApprovers_AuthorApprovalPrevented(t *testing.T) {
	rest, gql := restAndGQLWithAuthor(3, testUserAlice, testUserBob)

	want := []string{testUserAlice, testUserBob}
	assertRequiredApprovers(t, want, rest)
	assertRequiredApprovers(t, want, gql)
	assert.Equal(t, rest.LockedApprovers(), gql.LockedApprovers())
	assert.Equal(t, map[string][]string{testUserAlice: {testRuleTeam}, testUserBob: {testRuleTeam}},
		gql.LockedApprovers(), "both remaining members are locked")
}

// When the project lets the author approve, priya is eligible like anyone
// else: any 2 of the 3 approvals do, so no one is required.
func TestRequiredApprovers_AuthorApprovalAllowed(t *testing.T) {
	rest, gql := restAndGQLWithAuthor(2, testUserPriya, testUserAlice, testUserBob)

	assertRequiredApprovers(t, nil, rest)
	assertRequiredApprovers(t, nil, gql)
	assert.Empty(t, rest.LockedApprovers())
	assert.Empty(t, gql.LockedApprovers())
}

// TestMapMRFromGraphQL_ManagedRuleWithAnIneligibleMember covers a managed rule
// of alice and bob needing 2 approvals that GraphQL lists with alice as its
// only eligible approver (bob pushed a commit on a project preventing
// committer approval): alice is an approver, and bob stays a managed member.
func TestMapMRFromGraphQL_ManagedRuleWithAnIneligibleMember(t *testing.T) {
	g := gqlMRWithRules([]testRule{{approversRuleName, 2, []string{testUserAlice}}})
	g.ApprovalState.Rules[0].Users.Nodes = []pkggitlab.GQLUser{{Username: testUserAlice}, {Username: testUserBob}}

	got := MapMRFromGraphQL(g)

	assert.Equal(t, []string{testUserAlice}, got.Approvers)
	assert.Equal(t, []string{testUserAlice, testUserBob}, got.ManagedApprovers())
}

// TestMapMR_ManagedRuleWithAnIneligibleMember is the REST read of the same
// rule: bob's ID comes from the rule's users, so a write can keep him.
func TestMapMR_ManagedRuleWithAnIneligibleMember(t *testing.T) {
	rule := approvalRuleNeeding(approversRuleName, 2, testUserAlice)
	rule.EligibleApprovers[0].ID = 101
	rule.Users = []*gl.BasicUser{{ID: 101, Username: testUserAlice}, {ID: 102, Username: testUserBob}}
	m := mr(basicUser(testUserAlice, testUserAliceName), basicUser(testUserBob, testUserBobName))

	got := MapMR(m, nil, approvals(), []*gl.MergeRequestApprovalRule{rule})

	assert.Equal(t, []string{testUserAlice}, got.Approvers)
	assert.Equal(t, []string{testUserAlice, testUserBob}, got.ManagedApprovers())
	assert.Equal(t, map[string]int64{testUserAlice: 101, testUserBob: 102}, got.ManagedApproverIDs())
}

func TestMapMRFromGraphQL_OptionalApproverDoesNotHoldBackReadyToMerge(t *testing.T) {
	mr := gqlMRWithRules([]testRule{
		{testRuleLeads, 1, []string{testUserAlice}},
		{testRuleTeam, 1, []string{testUserBob, testUserCarol}},
	})
	mr.ApprovedBy.Nodes = []pkggitlab.GQLUser{{Username: testUserAlice}}

	assert.Equal(t, domain.PhaseReadyToMerge, MapMRFromGraphQL(mr).Phase,
		"bob and carol are optional: alice's approval is the only one required")
}

func gqlReviewer(username, name string) pkggitlab.GQLReviewer {
	return pkggitlab.GQLReviewer{GQLUser: pkggitlab.GQLUser{Username: username, Name: name}}
}

func reviewerWithState(username, state string) pkggitlab.GQLReviewer {
	r := gqlReviewer(username, username)
	r.MergeRequestInteraction = &struct {
		ReviewState string `json:"reviewState"`
	}{ReviewState: state}
	return r
}

func TestMapMRFromGraphQL_ReportedReviewState(t *testing.T) {
	tests := []struct {
		name      string
		state     string
		commented bool
		want      domain.ReviewerState
		wantPhase domain.MRPhase
	}{
		{"reviewed without comments", "REVIEWED", false, domain.ReviewerCommented, domain.PhaseNeedsAuthorAction},
		{"requested changes", "REQUESTED_CHANGES", false, domain.ReviewerRequestedChanges, domain.PhaseNeedsAuthorAction},
		{"re-requested after a review", "UNREVIEWED", true, domain.ReviewerReReviewRequested, domain.PhaseNeedsReview},
		{"review in progress", "REVIEW_STARTED", false, domain.ReviewerNotStarted, domain.PhaseNeedsReview},
		{"unapproved keeps the derived state", "UNAPPROVED", true, domain.ReviewerCommented, domain.PhaseNeedsAuthorAction},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := gqlMR("gid://gitlab/Project/1", "1", "group/repo")
			g.Reviewers.Nodes = []pkggitlab.GQLReviewer{reviewerWithState(testUserAlice, tt.state)}
			if tt.commented {
				var d pkggitlab.GQLDiscussion
				d.Notes.Nodes = []pkggitlab.GQLNote{{
					Author: pkggitlab.GQLUser{Username: testUserAlice}, Body: "nit", CreatedAt: t1.Format(time.RFC3339),
				}}
				g.Discussions.Nodes = []pkggitlab.GQLDiscussion{d}
			}

			got := MapMRFromGraphQL(g)

			require.Len(t, got.Reviewers, 1)
			assert.Equal(t, tt.want, got.Reviewers[0].State)
			assert.Equal(t, tt.wantPhase, got.Phase)
		})
	}
}

func TestMapMRFromGraphQL_ApprovalWinsOverReportedState(t *testing.T) {
	g := gqlMR("gid://gitlab/Project/1", "1", "group/repo")
	g.Reviewers.Nodes = []pkggitlab.GQLReviewer{reviewerWithState(testUserAlice, "REVIEWED")}
	g.ApprovedBy.Nodes = []pkggitlab.GQLUser{{Username: testUserAlice}}

	got := MapMRFromGraphQL(g)

	require.Len(t, got.Reviewers, 1)
	assert.Equal(t, domain.ReviewerApproved, got.Reviewers[0].State)
}

func TestMergeMRFromGraphQL_AppliesReportedState(t *testing.T) {
	g := gqlMR("gid://gitlab/Project/1", "1", "group/repo")
	g.Reviewers.Nodes = []pkggitlab.GQLReviewer{reviewerWithState(testUserAlice, "REQUESTED_CHANGES")}
	cached := domain.MergeRequest{Reviewers: []domain.ReviewerInfo{{Username: testUserAlice}}}

	got := MergeMRFromGraphQL(g, cached)

	require.Len(t, got.Reviewers, 1)
	assert.Equal(t, domain.ReviewerRequestedChanges, got.Reviewers[0].State)
	assert.Equal(t, domain.PhaseNeedsAuthorAction, got.Phase)
}

func TestMapMR_ParticipantsIncludeResolvedThreadsAndNonReviewers(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	discussions := []*gl.Discussion{
		resolvedDiscussion(userNote(testUserAlice, t1)),
		discussion(userNote(testUserCarol, t2)),
		discussion(systemNote("requested review from @alice", t3)),
	}

	result := MapMR(m, discussions, approvals(testUserBob), nil)

	assert.Equal(t, []domain.Participant{
		{Username: testUserAlice},
		{Username: testUserBob, Approved: true},
		{Username: testUserCarol},
	}, result.Participants)
	require.Len(t, result.Reviewers, 1)
	assert.Equal(t, domain.ReviewerReReviewRequested, result.Reviewers[0].State,
		"asked again after a review whose threads are resolved")
}

func TestNormalizeDiscussionEventsGQL_ApprovalAndResolved(t *testing.T) {
	var open, resolved pkggitlab.GQLDiscussion
	open.Notes.Nodes = []pkggitlab.GQLNote{{
		Author: pkggitlab.GQLUser{Username: testUserAlice}, Body: approvedBody,
		System: true, CreatedAt: t1.Format(time.RFC3339),
	}}
	resolved.Notes.Nodes = []pkggitlab.GQLNote{{
		Author: pkggitlab.GQLUser{Username: testUserBob}, Body: "nit",
		Resolvable: true, Resolved: true, CreatedAt: t2.Format(time.RFC3339),
	}}

	events := normalizeDiscussionEventsGQL([]pkggitlab.GQLDiscussion{open, resolved})

	assert.Equal(t, []domain.DiscussionEvent{
		{AuthorUsername: testUserAlice, Timestamp: t1, Kind: domain.KindApproval},
		{AuthorUsername: testUserBob, Timestamp: t2, Kind: domain.KindComment, Resolved: true},
	}, events)
}

func TestMergeMRFromGraphQL_KeepsCachedParticipants(t *testing.T) {
	cached := domain.MergeRequest{Participants: []domain.Participant{{Username: testUserCarol}}}

	merged := MergeMRFromGraphQL(pkggitlab.GQLMergeRequest{}, cached)

	assert.Equal(t, cached.Participants, merged.Participants)
}

func TestMapMR_DatesApproversFromTheLedger(t *testing.T) {
	m := mr(basicUser(testUserAlice, testUserAliceName))
	entry := userNote(testUserBob, t3)
	entry.Body = domain.FormatApproverClaim(domain.ApproverClaim{Approvers: []string{testUserAlice}, HasPrior: true})
	discussions := []*gl.Discussion{
		discussion(systemNote("requested review from @alice", t1)), discussion(entry),
	}

	got := MapMR(m, discussions, approvals(), []*gl.MergeRequestApprovalRule{approvalRule("Approvers", testUserAlice)})

	require.Len(t, got.Reviewers, 1)
	assert.Equal(t, t3, got.Reviewers[0].WaitingSince)
}
