# Domain Model

All types live in `internal/domain/mr.go`. No external dependencies.

## ReviewerState

```go
type ReviewerState int

const (
    ReviewerNotStarted        ReviewerState = iota // assigned, no activity
    ReviewerCommented                              // left comments; ball in author's court
    ReviewerReReviewRequested                      // author re-requested; ball in reviewer's court
    ReviewerApproved                               // approved (terminal unless revoked)
    ReviewerRequestedChanges                       // asked for changes; ball in author's court
)
```

### State derivation (from GitLab discussion timeline)

For each formally assigned reviewer, scan discussions chronologically and evaluate
these conditions in order — the first match wins:

| Condition | State |
|---|---|
| Reviewer has approved | `Approved` |
| Reviewer reviewed before their last review request, and has no unresolved comment after it | `ReReviewRequested` |
| Reviewer has an unresolved comment | `Commented` |
| otherwise | `NotStarted` |

A review is a comment, a submitted review or an approval. Comments in a **resolved** thread do not
make a reviewer `Commented` (they no longer hold the MR in the author's court), but they are still a
past review, and still make their author a participant (see `Participants` below).

GitLab emits the identical "requested review from @X" note both when a reviewer is first assigned
and when the author genuinely re-requests review, so a request with no earlier review is never read
as a re-review.

System notes read (`gitlabadpt.systemNoteEvents`): `requested review from @a, @b, and @c` (one request
per name; names after `removed review request for` are left out), `approved this merge request`,
`unapproved this merge request`, `reset approvals from @a …`, `left review comments`,
`requested changes`, `marked this merge request as **draft**` / `**ready**`. Approver-ledger notes
([ADR-0014](adr/0014-approver-change-announcements.md)) are not comments.

### WaitingSince derivation

Rules and reasons: [ADR-0021](adr/0021-phase-and-reviewer-timers.md).

| State | `WaitingSince` |
|---|---|
| `NotStarted`, `ReReviewRequested` | `ReviewDueSince`: the latest review request or loss of approval, else the MR's `CreatedAt`. For an approver, `ApproverSince` when that is later. Never before the MR left draft, and zero while it is one |
| `Commented`, `RequestedChanges` | `ReviewedAt`: the latest comment or submitted review; zero if none was recorded |
| `Approved` | zero (see `ApprovedAt` instead) |

`MergeRequest.DeriveTimes` computes these, and the MR's own times, once the states and approver flags
are final. `ApproverSince` comes from the approver ledger (`ApproversSince`) or, without an entry, from
comparing two reads of the MR (`MergeRequest.TrackApprovers`); it is zero when neither saw it happen.

### Reported review state

The GraphQL read also fetches each reviewer's own review state from GitLab
(`mergeRequestInteraction.reviewState`), and `ApplyReportedStates` lays it over the derived state:

| GitLab `reviewState` | State |
|---|---|
| `REVIEWED` (a review submitted with "Comment") | `Commented` |
| `REQUESTED_CHANGES` | `RequestedChanges` |
| `UNREVIEWED`, `REVIEW_STARTED` | `ReReviewRequested` if the derived state shows a past review, otherwise `NotStarted` |
| `APPROVED`, `UNAPPROVED` | the derived state: the approved-by set is the authority on approvals |

An `Approved` reviewer is never overridden. GitLab resets a reviewer to `UNREVIEWED` when the
author re-requests their review, which is what moves them to `ReReviewRequested`. `WaitingSince`
is derived after this step. The REST read has no reported state and keeps the derived one.

Active reviewers = those in the MR's formal **Reviewers** field only.
Commenters not in that field are ignored for phase computation, but are recorded in
`MergeRequest.Participants` (`DeriveParticipants`): everyone who commented, approved or requested
changes, in any thread, plus everyone whose approval stands, sorted by username.

## MRPhase

```go
type MRPhase int

const (
    PhaseDraft           MRPhase = iota // MR is still a draft
    PhaseNeedsReview                    // ball is in reviewer(s)' court
    PhaseNeedsAuthorAction              // ball is in author's court
    PhaseReadyToMerge                   // all threads resolved + enough approvals
)
```

### Phase classification rules (evaluated in order)

1. `PhaseDraft` — if GitLab `draft: true`
2. `PhaseNeedsAuthorAction` — if ANY active reviewer is `RequestedChanges` (an MR whose changes
   were requested is never approved, whatever its approvals)
3. `PhaseReadyToMerge` (labeled "Approved" in the TUI) — if there is at least one designated
   **Approver** among the reviewers and every one of them has approved
4. `PhaseNeedsAuthorAction` — if ANY active reviewer is `Commented`
5. `PhaseReadyToMerge` — if there are no designated Approvers and at least one reviewer has
   approved. GitLab would let such an MR merge with no approval; the team waits for one.
6. `PhaseNeedsReview` — otherwise (no reviewer approved yet, no reviewers, or some designated
   Approvers have not approved)

Rule 4 takes precedence over rule 5 in mixed states (some commented, some re-requested).
`detailed_merge_status` does not gate this classification — it only tints an Approved card green
(mergeable) or red (something still blocks it); see `DetailedMergeStatus` below.

## MRKey

```go
type MRKey struct {
    ProjectID int
    IID       int
}
```

Uniquely identifies a merge request across all sources, independent of position in any slice or
column — the single identity type for selection tracking, dedup, and snapshot-cache lookups (see
docs/adr/0005-incremental-fetch-and-selection-identity.md). `MergeRequest.Key()` returns it.

## MergeRequest

```go
type MergeRequest struct {
    ID           int
    IID          int    // per-project MR number
    ProjectID    int
    Title        string
    Author       string // GitLab username — canonical ID
    AuthorName   string // display name; falls back to Author if empty
    Assignee     string // GitLab username of the current assignee
    AssigneeName string // display name; falls back to Assignee if empty
    WebURL       string
    ProjectPath  string // namespace/project without domain, e.g. "group/repo"
    Description  string

    Phase               MRPhase
    DetailedMergeStatus string // raw value from GitLab's detailed_merge_status field — tints the
                                // Approved card green/red only, does not gate Phase (see above)
    SourceBranch        string
    TargetBranch        string
    Reviewers           []ReviewerInfo // Approvers appear first; distinguished by IsApprover

    // Approvers are the MR's required approvers: the members of every approval rule that
    // needs every member's approval (docs/adr/0016), regardless of whether they are currently
    // assigned as a reviewer on this MR. Distinct from ReviewerInfo.IsApprover, which only
    // flags entries already present in Reviewers.
    Approvers []string

    // ApproverRules are the rules Approvers is derived from: name, sorted eligible approvers,
    // Members (the users added to the rule), ApprovalsRequired, and Managed for
    // approvers_mrboard, the one rule mrboard writes (docs/adr/0002). Approvers of the other rules that require every member are locked
    // as far as mrboard is concerned (LockedApprovers); optional rules lock no one.
    ApproverRules []ApproverRule

    CreatedAt         time.Time
    UpdatedAt         time.Time // GitLab's updated_at; bumped on notes, reviewer changes, and
                                 // title/draft edits — but NOT reliably on approvals, so the
                                 // snapshot cache also cross-checks the live approvedBy set
                                 // before treating an MR as unchanged (docs/adr/0005)
    DraftSince        time.Time // last "marked as draft" note, or CreatedAt; zero unless a draft
    NonDraftSince     time.Time // last "marked as ready" note, or CreatedAt; zero for a draft
    WaitingSince      time.Time // when Needs Review / Needs Author Action started; zero otherwise
    ReadyToMergeSince time.Time // when the approvals were complete; zero unless PhaseReadyToMerge
                                // PhaseSince() picks the one matching Phase (ADR-0021);
                                // OpenSince() is the MR's age: DraftSince or NonDraftSince

    OpenThreads    int
    RoundTripCount int // review requests sent to someone who had already reviewed

    ReviewerSource bool // true when this MR came only from a reviewer-source fetch

    Participants []Participant // who commented, approved or requested changes; see ReviewerState

    IssueType string // populated asynchronously; "" means not yet fetched or no linked ticket
}

// Approval counts are derived at render time from Reviewers:
//   required = len(r where r.IsApprover)
//   given    = len(r where r.IsApprover && r.State == ReviewerApproved)
// If no reviewer has IsApprover=true, no approval display is shown.
```

## ReviewerInfo

```go
type ReviewerInfo struct {
    Username     string
    Name         string
    State        ReviewerState
    WaitingSince time.Time // when ball landed in their court (or author's)
    ApprovedAt   time.Time // zero unless State == ReviewerApproved
    IsApprover   bool      // true if this reviewer is a required approver of the MR
}
```

An **Approver** is a reviewer whose approval is required: an eligible approver of a regular MR-level
GitLab approval rule that needs at least one approval and at least as many as it has eligible
approvers ([ADR-0016](adr/0016-required-approvers.md)). A rule needing more than it has members is
one GitLab's read dropped members from, and every remaining member must approve. Members of a rule
needing fewer approvals than it has members (1 of 5), or none, are not approvers; a user in both a
required and an optional rule is one. The managed rule's (`approvers_mrboard`) eligible approvers
are always approvers. Eligible approvers are counted exactly as GitLab returns them: GitLab already
leaves out the author or committers when the project prevents their approval, and a managed member
left out is still kept on the rule by a save (`ManagedApprovers` reads the rule's members). Being
an Approver is not a separate role — it is a property of a reviewer. `IsApprover` is derived from
the MR's approval rules (REST `approval_state` rules: `approvals_required`, `eligible_approvers[].username`;
GraphQL `approvalState.rules`: `approvalsRequired`, `eligibleApprovers`) by `MergeRequest.ApplyApproverRules`. If no rule requires every member, all
`IsApprover` fields are false.

`WaitingSince` is computed and stored for every reviewer, approver or not — it says when their
current state began, and is not a display decision. Basic reviewers are
not held to a review SLA in mrboard's domain model, so the TUI only renders the hourglass/re-review
waiting duration for reviewers with `IsApprover == true` (see `docs/tui-conventions.md`). This
gating is applied at render time rather than by clearing `WaitingSince` for non-approvers, because
`IsApprover` can be recomputed independently of a full reviewer-state refresh (GitLab's approval
rules can change without bumping the MR's `UpdatedAt`) — zeroing the field would permanently lose
it for a reviewer later promoted to approver.

## Point of view: roles, concerns and lanes

Defined in `internal/domain/attention.go` (see `docs/adr/0017-point-of-view-mode.md`). Every rule
takes the user as a parameter: the board's point of view is the configured `current_user`, but the
rules work for any user.

- `RolesOf(user)` — `author`, `assignee`, `reviewer` (in the reviewer list, any state, required or
  not) and/or `participant` (in `Participants`).
- `RequiresReviewBy(user)` — the user is a **required reviewer**: a reviewer who is a required
  approver (`IsApprover`), or the MR's sole reviewer.
- `Concerns(user)` — the user is author or assignee, a required reviewer, or a participant (a
  reviewer in any state but `NotStarted` has participated). An optional reviewer who never took
  part is not concerned.
- `LaneFor(user)` — the MR's **lane** in the user's point of view, or false when it does not
  concern them. The owner's placement (author or assignee) wins over the reviewer's:

  | Lane | As author or assignee | As reviewer or participant |
  |---|---|---|
  | `Working` | `Draft`, or no reviewers | — |
  | `Rework` | `NeedsAuthorAction` (a reviewer `Commented` or `RequestedChanges`) | — |
  | `WaitingForReviews` | `NeedsReview` with at least one reviewer | — |
  | `Reviewing` | — | any state but `Approved`; a non-reviewer participant who has not approved |
  | `Approved` | `ReadyToMerge` | `Approved`, or a non-reviewer participant whose approval stands |

- `AwaitsReviewFrom(user)` — the next move is the user's review: a non-draft MR they do not own
  where they are `ReReviewRequested`, or `NotStarted` as a required reviewer.
- `NeedsAttention(user)` — the ball is in the user's court: `AwaitsReviewFrom`, or the owner's MR
  in lane `Rework` or `Approved`. Drives the card highlight in every view; in the lane layout,
  highlighted cards sort to the top of their lane.
- `NeedsReviewBy(user)` — review **workload** for the load view: the MR is not merged, not a draft,
  and the user's own reviewer entry is an approver who has not yet `Approved`, or is in state
  `Commented`, `RequestedChanges` or `ReReviewRequested`. A user eligible under an approval rule but
  not in the reviewer list does not count. Surfaced as `needs_my_review` by `mrboard fetch`.

## Review size and review load

Defined in `internal/domain/reviewsize.go` and `internal/domain/service/mrsvc/load.go` (see
`docs/adr/0015-review-load-view.md`). Neither term claims to measure review *time*.

**Review size** is an MR's number of counted changed lines: additions plus deletions summed over
its **counted files**, so a modified line counts twice.

```go
type ReviewSize struct {
    Lines int
    Known bool // false: stats not fetched or diff overflow — never read as zero
}
```

- Counted files are every file in the MR diff except those matching a built-in glob (lock files,
  `vendor/`, minified assets, generated code, ...), a `review_size.exclude` glob, or a path the
  project's root `.gitattributes` marks `gitlab-generated` or `linguist-generated` (the MR's own
  version of the file when its diff changes it).
  `SizeExclusions.MeasureReviewSize` applies them to per-file `FileDiffStat`s; `SizeExclusionsFor`
  is the per-MR lookup shared by `mrboard fetch` and the load.
- A **size bucket** (`SizeBucket`: S ≤ 100, M ≤ 400, L ≤ 1000, XL above, `?` unknown; thresholds
  configurable) is a label only. Sorting and every total use the raw line count.
- An unknown size shows `?`; a `LoadTotal` sums the known sizes and is `Partial` (`1240+`).

**Review load** is an approver's sum of the review sizes of the MRs they are responsible to
approve: assigned reviewers with `IsApprover`, in any reviewer state, on open MRs and on MRs
merged since the sprint start.

- Every assigned approver is credited the MR's **full** size. Person loads can therefore exceed the
  team total; a per-ticket total and the team total count each MR once.
- Re-review rounds add nothing, and approving does not remove load: an approved MR stays at full
  size, marked approved. Only the "remaining only" option hides it.
- The population is the active sprint: MRs whose ticket key is in the sprint's issue keys, open or
  merged on or after the sprint start, plus unticketed MRs in a "no ticket" group. Closed unmerged
  MRs are excluded. An MR is merged when `MergedAt` is set.
- Roster members each get a person group; approvers outside the roster collapse into one "others"
  group. An MR with no approver carries no person load but counts in its ticket group and the team
  total.

## Time helpers

`FormatDuration(d time.Duration) string` lives in `internal/domain/mr.go`:
- `< 1m`
- `45m`
- `3h 20m`
- `2d 4h`
