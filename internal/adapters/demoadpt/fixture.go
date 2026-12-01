package demoadpt

import (
	"embed"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/ceffo/mrboard/internal/domain"
)

//go:embed fixture/*.yaml
var fixtureFS embed.FS

const (
	fixtureSchema = 1
	fixtureDir    = "fixture"
	// DefaultFixture is the dataset `mrboard --demo` runs against, and the one
	// the README recording is made from.
	DefaultFixture = "gif"
)

// Fixtures returns the name of every embedded dataset, sorted.
func Fixtures() []string {
	entries, err := fixtureFS.ReadDir(fixtureDir)
	if err != nil {
		return nil // an embed.FS with a matched pattern always has its directory
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".yaml"); ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Settings are the demo session's overrides of the in-memory config the demo
// otherwise starts from. The zero value of every field leaves the default alone,
// so a fixture without a settings block behaves exactly as the demo always has.
// They live in the fixture because they are part of the scenario: the same board
// behaves differently with a feature on and off, and a dataset exercising one
// must not have its setup contradicted by another's.
type Settings struct {
	// CurrentUser is the username the board treats as "me".
	CurrentUser string
	// Team is the roster the reviewer editor's set-team action and automatic
	// reviewer assignment read. Empty keeps the default roster.
	Team []string
	// AutoAssignReviewers turns automatic reviewer assignment on.
	AutoAssignReviewers bool
	// AnnounceApproverChanges turns approver-change announcements on, against
	// the in-memory ledger (ApproverClaims).
	AnnounceApproverChanges bool
}

type fixtureSettings struct {
	CurrentUser         string   `yaml:"current_user"`
	Team                []string `yaml:"team"`
	AutoAssignReviewers bool     `yaml:"auto_assign_reviewers"`
	// AnnounceApproverChanges mirrors Settings.AnnounceApproverChanges.
	AnnounceApproverChanges bool `yaml:"announce_approver_changes"`
}

// fixtureFile mirrors a fixture/<name>.yaml file. Field names deliberately
// describe capabilities (issue_types, merge_status) rather than any vendor, so
// the fixture reads as demo data for a review board and not for one provider.
type fixtureFile struct {
	Schema             int               `yaml:"schema"`
	Settings           fixtureSettings   `yaml:"settings"`
	SnapshotWrittenAgo string            `yaml:"snapshot_written_ago"`
	People             []fixturePerson   `yaml:"people"`
	Projects           []fixtureProject  `yaml:"projects"`
	IssueTypes         map[string]string `yaml:"issue_types"`
	SprintTicketKeys   []string          `yaml:"sprint_ticket_keys"`
	Sprint             *fixtureSprint    `yaml:"sprint"`
	MergeRequests      []fixtureMR       `yaml:"merge_requests"`
	Faults             fixtureFaults     `yaml:"faults"`
}

// fixtureFaults injects failures into a demo session, so a scenario can show
// how the board rides out a failed refresh. Each list holds the 1-based
// numbers of the calls that fail, counted from boot.
type fixtureFaults struct {
	// FailedFetches are the MR fetches that list nothing and report an error.
	FailedFetches []int `yaml:"failed_fetches"`
	// MissingSprintReads are the active-sprint reads that report no sprint.
	MissingSprintReads []int `yaml:"missing_sprint_reads"`
}

// callSet indexes a faults list by call number; calls count from 1.
func callSet(field string, calls []int) (map[int]bool, error) {
	set := make(map[int]bool, len(calls))
	for _, n := range calls {
		if n < 1 {
			return nil, fmt.Errorf("demoadpt: faults %s: call number %d, want 1 or more", field, n)
		}
		set[n] = true
	}
	return set, nil
}

// fixtureSprint dates the demo's active sprint relative to boot, like the
// fixture's other timestamps, so the sprint is always current. A fixture that
// omits it still loads and serves a sprint with zero dates.
type fixtureSprint struct {
	Name       string `yaml:"name"`
	StartedAgo string `yaml:"started_ago"`
	EndsIn     string `yaml:"ends_in"`
}

type fixturePerson struct {
	Username string `yaml:"username"`
	Name     string `yaml:"name"`
	UserID   int64  `yaml:"user_id"`
}

type fixtureProject struct {
	ID      int64    `yaml:"id"`
	Path    string   `yaml:"path"`
	Members []string `yaml:"members"`
	// GitAttributes is the project's root .gitattributes, read on every target branch.
	GitAttributes string `yaml:"gitattributes"`
}

type fixtureReviewer struct {
	Username    string `yaml:"username"`
	Approver    bool   `yaml:"approver"`
	State       string `yaml:"state"`
	WaitingAgo  string `yaml:"waiting_ago"`
	ApprovedAgo string `yaml:"approved_ago"`
}

type fixtureNote struct {
	Author     string `yaml:"author"`
	Body       string `yaml:"body"`
	CreatedAgo string `yaml:"created_ago"`
}

type fixtureThread struct {
	Resolved bool          `yaml:"resolved"`
	Notes    []fixtureNote `yaml:"notes"`
}

type fixtureFileDiff struct {
	OldPath     string `yaml:"old_path"`
	NewPath     string `yaml:"new_path"`
	NewFile     bool   `yaml:"new_file"`
	DeletedFile bool   `yaml:"deleted_file"`
	RenamedFile bool   `yaml:"renamed_file"`
	TooLarge    bool   `yaml:"too_large"`
	Added       int    `yaml:"added"`
	Removed     int    `yaml:"removed"`
	Diff        string `yaml:"diff"`
}

type fixtureDiff struct {
	BaseSHA string            `yaml:"base_sha"`
	HeadSHA string            `yaml:"head_sha"`
	Files   []fixtureFileDiff `yaml:"files"`
}

// fixtureApprovalRule is an approval rule mrboard did not create, such as one
// copied from the project's settings.
type fixtureApprovalRule struct {
	Name      string   `yaml:"name"`
	Approvers []string `yaml:"approvers"`
	// ApprovalsRequired is how many approvals the rule needs; absent means every
	// approver's.
	ApprovalsRequired *int `yaml:"approvals_required"`
}

type fixtureMR struct {
	ProjectID    int    `yaml:"project_id"`
	IID          int    `yaml:"iid"`
	ID           int    `yaml:"id"`
	Title        string `yaml:"title"`
	Author       string `yaml:"author"`
	Assignee     string `yaml:"assignee"`
	Draft        bool   `yaml:"draft"`
	MergeStatus  string `yaml:"merge_status"`
	SourceBranch string `yaml:"source_branch"`
	TargetBranch string `yaml:"target_branch"`
	CreatedAgo   string `yaml:"created_ago"`
	UpdatedAgo   string `yaml:"updated_ago"`
	// MergedAgo, when set, makes the MR merged that long before boot: it is
	// listed only by a fetch whose MergedSince it reaches.
	MergedAgo      string `yaml:"merged_ago"`
	OpenThreads    int    `yaml:"open_threads"`
	RoundTrips     int    `yaml:"round_trips"`
	ReviewerSource bool   `yaml:"reviewer_source"`
	Description    string `yaml:"description"`
	// Approvers are the members of the rule mrboard writes; ApprovalRules are
	// the MR's other approval rules, which mrboard never changes.
	Approvers     []string              `yaml:"approvers"`
	ApprovalRules []fixtureApprovalRule `yaml:"approval_rules"`
	Reviewers     []fixtureReviewer     `yaml:"reviewers"`
	Threads       []fixtureThread       `yaml:"threads"`
	Diff          *fixtureDiff          `yaml:"diff"`
	// Participants are users outside the reviewer list who took part in the
	// review; reviewers who acted are participants without being listed here.
	Participants []fixtureParticipant `yaml:"participants"`
}

// fixtureParticipant is a non-reviewer who commented on or approved an MR.
type fixtureParticipant struct {
	Username string `yaml:"username"`
	Approved bool   `yaml:"approved"`
}

// reviewerStates maps the fixture's state names onto the domain enum. The names
// are exactly domain.ReviewerState.String()'s output; a test asserts this map
// covers every state so a new one cannot be added without updating the fixture
// vocabulary.
var reviewerStates = map[string]domain.ReviewerState{
	"not_started":         domain.ReviewerNotStarted,
	"commented":           domain.ReviewerCommented,
	"re_review_requested": domain.ReviewerReReviewRequested,
	"approved":            domain.ReviewerApproved,
	"requested_changes":   domain.ReviewerRequestedChanges,
}

// offsetPattern matches the fixture's `<n>d<n>h<n>m` age syntax. time.ParseDuration
// has no day unit and "2976h" is unreadable for "4 months", so the fixture uses
// the same vocabulary domain.FormatDuration prints.
var offsetPattern = regexp.MustCompile(`^(?:(\d+)d)?(?:(\d+)h)?(?:(\d+)m)?$`)

// parseOffset converts a fixture age like "124d4h" or "9h37m" into a duration.
// An empty string is a zero duration, which callers treat as "field unset".
func parseOffset(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	m := offsetPattern.FindStringSubmatch(s)
	if m == nil || (m[1] == "" && m[2] == "" && m[3] == "") {
		return 0, fmt.Errorf("demoadpt: malformed age offset %q, want <n>d<n>h<n>m", s)
	}
	part := func(raw string) time.Duration {
		if raw == "" {
			return 0
		}
		n, _ := strconv.Atoi(raw) //nolint:errcheck // the regexp guarantees digits
		return time.Duration(n)
	}
	return part(m[1])*24*time.Hour + part(m[2])*time.Hour + part(m[3])*time.Minute, nil
}

// loadFixture parses the named embedded dataset and materialises it against
// bootAt, so every rendered age is measured from a single anchor and nothing
// drifts as the fixture ages in git.
func loadFixture(name string, bootAt time.Time, baseURL string) (*dataset, error) {
	if !slices.Contains(Fixtures(), name) {
		return nil, fmt.Errorf("demoadpt: unknown fixture %q, available: %s", name, strings.Join(Fixtures(), ", "))
	}
	raw, err := fixtureFS.ReadFile(fixtureDir + "/" + name + ".yaml")
	if err != nil {
		return nil, fmt.Errorf("demoadpt: read fixture: %w", err)
	}
	var f fixtureFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("demoadpt: parse fixture: %w", err)
	}
	if f.Schema != fixtureSchema {
		return nil, fmt.Errorf("demoadpt: fixture schema %d, want %d", f.Schema, fixtureSchema)
	}

	ago := func(s string) (time.Time, error) {
		d, err := parseOffset(s)
		if err != nil {
			return time.Time{}, err
		}
		if d == 0 {
			return time.Time{}, nil
		}
		return bootAt.Add(-d), nil
	}

	ds := &dataset{
		people:         make(map[string]fixturePerson, len(f.People)),
		peopleByID:     make(map[int64]fixturePerson, len(f.People)),
		projectPaths:   make(map[int]string, len(f.Projects)),
		generatedRules: make(map[int][]domain.GeneratedRule, len(f.Projects)),
		members:        make(map[int][]domain.ProjectMember, len(f.Projects)),
		issueTypes:     f.IssueTypes,
		sprintKeys:     f.SprintTicketKeys,
		settings: Settings{
			CurrentUser:             f.Settings.CurrentUser,
			Team:                    f.Settings.Team,
			AutoAssignReviewers:     f.Settings.AutoAssignReviewers,
			AnnounceApproverChanges: f.Settings.AnnounceApproverChanges,
		},
		threads: make(map[domain.MRKey][]domain.Thread),
		diffs:   make(map[domain.MRKey]domain.MRDiff),
		drafts:  make(map[domain.MRKey]bool),
	}
	if ds.failedFetches, err = callSet("failed_fetches", f.Faults.FailedFetches); err != nil {
		return nil, err
	}
	if ds.missingSprintReads, err = callSet("missing_sprint_reads", f.Faults.MissingSprintReads); err != nil {
		return nil, err
	}
	for _, p := range f.People {
		ds.people[p.Username] = p
		ds.peopleByID[p.UserID] = p
	}
	for _, pr := range f.Projects {
		ds.projectPaths[int(pr.ID)] = pr.Path
		ds.generatedRules[int(pr.ID)] = domain.ParseGeneratedRules(pr.GitAttributes)
		for _, u := range pr.Members {
			p, ok := ds.people[u]
			if !ok {
				return nil, fmt.Errorf("demoadpt: project %d lists unknown member %q", pr.ID, u)
			}
			ds.members[int(pr.ID)] = append(ds.members[int(pr.ID)],
				domain.ProjectMember{UserID: p.UserID, Username: p.Username, Name: p.Name})
		}
	}

	if f.Sprint != nil {
		ds.hasSprint = true
		ds.sprintName = f.Sprint.Name
		if ds.sprintStart, err = ago(f.Sprint.StartedAgo); err != nil {
			return nil, fmt.Errorf("demoadpt: sprint started_ago: %w", err)
		}
		d, err := parseOffset(f.Sprint.EndsIn)
		if err != nil {
			return nil, fmt.Errorf("demoadpt: sprint ends_in: %w", err)
		}
		if d != 0 {
			ds.sprintEnd = bootAt.Add(d)
		}
	}
	if ds.snapshotWrittenAt, err = ago(f.SnapshotWrittenAgo); err != nil {
		return nil, err
	}

	for _, fm := range f.MergeRequests {
		mr, err := buildMR(fm, ds, baseURL, ago)
		if err != nil {
			return nil, err
		}
		key := mr.Key()
		var diff domain.MRDiff
		if fm.Diff != nil {
			diff = buildDiff(*fm.Diff)
		} else {
			// Every MR needs a diff: the diff view is one keypress from any card,
			// and a card that answers "no files changed" reads as a broken demo.
			// Only the MRs whose diff is worth showing off spell one out.
			diff = syntheticDiff(mr)
		}
		mr.HeadSHA, mr.DiffStats = diff.HeadSHA, diffStatsOf(diff)
		mr.GeneratedRules = ds.generatedRules[mr.ProjectID]
		ds.mrs = append(ds.mrs, mr)
		ds.drafts[key] = fm.Draft
		ds.diffs[key] = diff
		if len(fm.Threads) > 0 {
			th, err := buildThreads(fm.Threads, ago)
			if err != nil {
				return nil, err
			}
			ds.threads[key] = th
		}
	}
	return ds, nil
}

func buildMR(
	fm fixtureMR, ds *dataset, baseURL string,
	ago func(string) (time.Time, error),
) (domain.MergeRequest, error) {
	author, ok := ds.people[fm.Author]
	if !ok {
		return domain.MergeRequest{}, fmt.Errorf("demoadpt: MR !%d has unknown author %q", fm.IID, fm.Author)
	}
	path, ok := ds.projectPaths[fm.ProjectID]
	if !ok {
		return domain.MergeRequest{}, fmt.Errorf("demoadpt: MR !%d has unknown project %d", fm.IID, fm.ProjectID)
	}

	reviewers := make([]domain.ReviewerInfo, 0, len(fm.Reviewers))
	for _, fr := range fm.Reviewers {
		p, ok := ds.people[fr.Username]
		if !ok {
			return domain.MergeRequest{}, fmt.Errorf("demoadpt: MR !%d has unknown reviewer %q", fm.IID, fr.Username)
		}
		state, ok := reviewerStates[fr.State]
		if !ok {
			return domain.MergeRequest{}, fmt.Errorf("demoadpt: MR !%d reviewer %q has unknown state %q",
				fm.IID, fr.Username, fr.State)
		}
		waiting, err := ago(fr.WaitingAgo)
		if err != nil {
			return domain.MergeRequest{}, err
		}
		approved, err := ago(fr.ApprovedAgo)
		if err != nil {
			return domain.MergeRequest{}, err
		}
		reviewers = append(reviewers, domain.ReviewerInfo{
			Username: p.Username, Name: p.Name, State: state,
			WaitingSince: waiting, ApprovedAt: approved, IsApprover: fr.Approver,
		})
	}

	createdAt, err := ago(fm.CreatedAgo)
	if err != nil {
		return domain.MergeRequest{}, err
	}
	updatedAt, err := ago(fm.UpdatedAgo)
	if err != nil {
		return domain.MergeRequest{}, err
	}
	mergedAt, err := ago(fm.MergedAgo)
	if err != nil {
		return domain.MergeRequest{}, err
	}

	assignee, assigneeName := fm.Author, author.Name
	if fm.Assignee != "" {
		a, ok := ds.people[fm.Assignee]
		if !ok {
			return domain.MergeRequest{}, fmt.Errorf("demoadpt: MR !%d has unknown assignee %q", fm.IID, fm.Assignee)
		}
		assignee, assigneeName = a.Username, a.Name
	}
	target := fm.TargetBranch
	if target == "" {
		target = "main"
	}

	mr := domain.MergeRequest{
		ID: fm.ID, IID: fm.IID, ProjectID: fm.ProjectID,
		Title: fm.Title, Description: fm.Description,
		Author: author.Username, AuthorName: author.Name,
		Assignee: assignee, AssigneeName: assigneeName,
		ProjectPath:         path,
		WebURL:              fmt.Sprintf("%s/%s/-/merge_requests/%d", strings.TrimRight(baseURL, "/"), path, fm.IID),
		DetailedMergeStatus: fm.MergeStatus,
		SourceBranch:        fm.SourceBranch, TargetBranch: target,
		Reviewers: reviewers, Approvers: fm.Approvers, ApproverRules: approverRules(fm, author.Username),
		CreatedAt: createdAt, UpdatedAt: updatedAt, MergedAt: mergedAt,
		OpenThreads: fm.OpenThreads, RoundTripCount: fm.RoundTrips,
		ReviewerSource: fm.ReviewerSource,
	}
	for _, p := range fm.Participants {
		mr.Participants = append(mr.Participants, domain.Participant{Username: p.Username, Approved: p.Approved})
	}
	lockApprovers(&mr)
	applyDerivedFields(&mr, fm.Draft)
	return mr, nil
}

// approverRules returns fm's managed rule (when it lists approvers), which
// needs every member's approval as the one mrboard writes does, followed by its
// other rules. Like GitLab on a project that prevents author approval, its
// default, a rule's eligible approvers leave out author; its members keep them.
func approverRules(fm fixtureMR, author string) []domain.ApproverRule {
	var rules []domain.ApproverRule
	if len(fm.Approvers) > 0 {
		set := domain.NormalizeApprovers(fm.Approvers)
		rules = append(rules, domain.ApproverRule{
			Name: domain.ManagedApproverRuleName, Approvers: eligible(set, author), Members: set,
			ApprovalsRequired: len(set), Managed: true,
		})
	}
	for _, r := range fm.ApprovalRules {
		set := domain.NormalizeApprovers(r.Approvers)
		required := len(set)
		if r.ApprovalsRequired != nil {
			required = *r.ApprovalsRequired
		}
		rules = append(rules, domain.ApproverRule{
			Name: r.Name, Approvers: eligible(set, author), Members: set, ApprovalsRequired: required,
		})
	}
	return rules
}

// excludeAuthor leaves mr's author out of every rule's eligible approvers, as
// GitLab's read after a write does, and re-derives the approvers.
func excludeAuthor(mr *domain.MergeRequest) {
	rules := slices.Clone(mr.ApproverRules)
	for i := range rules {
		rules[i].Approvers = eligible(rules[i].Approvers, mr.Author)
	}
	mr.ApplyApproverRules(rules)
}

// eligible returns members without author.
func eligible(members []string, author string) []string {
	return slices.DeleteFunc(slices.Clone(members), func(u string) bool { return u == author })
}

// lockApprovers adds the required approvers of mr's unmanaged rules to
// Approvers and flags those among its reviewers, as GitLab's rules would.
func lockApprovers(mr *domain.MergeRequest) {
	required := domain.RequiredApprovers(mr.ApproverRules)
	if len(required) == 0 {
		return
	}
	mr.Approvers = domain.NormalizeApprovers(append(slices.Clone(mr.Approvers), required...))
	for i := range mr.Reviewers {
		if slices.Contains(required, mr.Reviewers[i].Username) {
			mr.Reviewers[i].IsApprover = true
		}
	}
}

// applyDerivedFields recomputes Phase, WaitingSince and ReadyToMergeSince from
// the draft flag and reviewer set, in the same order gitlabadpt's mapper does.
// Called on load and again after every in-memory write, so promoting a reviewer
// to an approver moves the card between columns exactly as it would against a
// real instance.
//
// draft is passed in because domain.MergeRequest has no draft field — the phase
// is the only place that bit survives, so the dataset has to remember it.
func applyDerivedFields(mr *domain.MergeRequest, draft bool) {
	mr.Participants = deriveParticipants(*mr)
	mr.Phase = domain.ClassifyPhase(draft, mr.DetailedMergeStatus == "mergeable", mr.Reviewers)
	mr.WaitingSince = domain.DeriveWaitingSince(mr.Phase, mr.Reviewers, mr.CreatedAt)
	mr.ReadyToMergeSince = time.Time{}
	if mr.Phase == domain.PhaseReadyToMerge {
		var latest time.Time
		for _, r := range mr.Reviewers {
			if r.State == domain.ReviewerApproved && r.ApprovedAt.After(latest) {
				latest = r.ApprovedAt
			}
		}
		mr.ReadyToMergeSince = latest
	}
}

// deriveParticipants returns mr's participants: those it already records, plus
// every reviewer who acted (any state but NotStarted), whose approval stands
// exactly when their state is Approved. Sorted by username, as the GitLab read
// returns them.
func deriveParticipants(mr domain.MergeRequest) []domain.Participant {
	byName := make(map[string]domain.Participant, len(mr.Participants)+len(mr.Reviewers))
	for _, p := range mr.Participants {
		byName[p.Username] = p
	}
	for _, r := range mr.Reviewers {
		if r.State == domain.ReviewerNotStarted {
			continue
		}
		byName[r.Username] = domain.Participant{Username: r.Username, Approved: r.State == domain.ReviewerApproved}
	}
	if len(byName) == 0 {
		return nil
	}
	out := make([]domain.Participant, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

func buildThreads(fts []fixtureThread, ago func(string) (time.Time, error)) ([]domain.Thread, error) {
	out := make([]domain.Thread, 0, len(fts))
	for _, ft := range fts {
		notes := make([]domain.DiscussionNote, 0, len(ft.Notes))
		for _, fn := range ft.Notes {
			at, err := ago(fn.CreatedAgo)
			if err != nil {
				return nil, err
			}
			notes = append(notes, domain.DiscussionNote{Author: fn.Author, Body: fn.Body, CreatedAt: at})
		}
		out = append(out, domain.Thread{Notes: notes, Resolved: ft.Resolved})
	}
	return out, nil
}

// Arbitrary primes, used only to spread the synthetic SHAs apart so two MRs do
// not display the same base/head refs. Nothing verifies them.
const (
	baseSHAFactor = 7919
	headSHAFactor = 104729
)

// Line counts of the synthetic diff body below, kept in sync by hand.
const (
	syntheticLinesAdded   = 8
	syntheticLinesRemoved = 1
)

// syntheticDiff builds a small, plausible one-file diff for an MR the fixture
// does not spell one out for, so pressing the diff key on any card shows
// something. Derived deterministically from the MR's own fields, so it stays
// stable across runs.
func syntheticDiff(mr domain.MergeRequest) domain.MRDiff {
	branch := mr.SourceBranch
	if branch == "" {
		branch = "topic"
	}
	path := "internal/" + strings.ReplaceAll(branch, "-", "_") + ".go"
	body := fmt.Sprintf(`@@ -18,6 +18,14 @@ package internal
 // %s
 func handle(req Request) (Response, error) {
-	return legacyHandle(req)
+	if err := req.Validate(); err != nil {
+		return Response{}, fmt.Errorf("%%s: %%w", req.Name, err)
+	}
+	return handleV2(req)
 }
+
+// handleV2 is the replacement path introduced by !%d.
+func handleV2(req Request) (Response, error) {
+	return Response{OK: true}, nil
+}
`, mr.Title, mr.IID)

	return domain.MRDiff{
		BaseSHA: fmt.Sprintf("%040x", mr.ID*baseSHAFactor),
		HeadSHA: fmt.Sprintf("%040x", mr.ID*headSHAFactor),
		Files: []domain.FileDiff{{
			OldPath: path, NewPath: path,
			Diff: body, LinesAdded: syntheticLinesAdded, LinesRemoved: syntheticLinesRemoved,
		}},
	}
}

func buildDiff(fd fixtureDiff) domain.MRDiff {
	files := make([]domain.FileDiff, 0, len(fd.Files))
	for _, ff := range fd.Files {
		old := ff.OldPath
		if old == "" {
			old = ff.NewPath
		}
		files = append(files, domain.FileDiff{
			OldPath: old, NewPath: ff.NewPath,
			NewFile: ff.NewFile, DeletedFile: ff.DeletedFile,
			RenamedFile: ff.RenamedFile, TooLarge: ff.TooLarge,
			Diff: ff.Diff, LinesAdded: ff.Added, LinesRemoved: ff.Removed,
		})
	}
	return domain.MRDiff{BaseSHA: fd.BaseSHA, HeadSHA: fd.HeadSHA, Files: files}
}

// diffStatsOf derives an MR's per-file diff stats from its fixture diff, so the
// review size the demo reports matches the diff view.
func diffStatsOf(diff domain.MRDiff) []domain.FileDiffStat {
	stats := make([]domain.FileDiffStat, 0, len(diff.Files))
	for _, f := range diff.Files {
		stats = append(stats, domain.FileDiffStat{Path: f.NewPath, Additions: f.LinesAdded, Deletions: f.LinesRemoved})
	}
	return stats
}
