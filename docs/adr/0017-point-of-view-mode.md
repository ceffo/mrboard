# ADR-0017: My View Is a Point of View With Its Own Lanes, Not a Filter

**Status**: Accepted. Supersedes ADR-0013 (My View visibility and attention).

## Context

My View was a filter over the phase board: it hid MRs that did not concern the user and kept the
global phase columns (Draft, Needs Review, Needs Author Action, Approved). Those columns describe the
MR, not the user's relation to it, so the view could not answer the questions it exists for:

1. What reviews are required of me?
2. Which of my MRs wait for review?
3. Which of my MRs are in progress, and which need rework?
4. What has reached approval, mine or approved by me?

Its visibility rule (ADR-0013: author, assignee, or any counting reviewer) also showed MRs where the
user is an optional reviewer who never engaged, and missed MRs the user reviewed without being in the
reviewer list.

## Decision

My View becomes a **point of view**: the board seen from one user, with its own lanes. The user is a
parameter of every rule (`username`), never "the current user" baked in, so viewing as another user
later is a header choice, not a domain change.

### Who an MR concerns

An open MR concerns a user when any of these holds:

- they are its **author** or **assignee**;
- their review is **required**: they are a reviewer and either
  - a **required approver** in the ADR-0016 sense (`IsApprover`), or
  - the MR's **sole reviewer**;
- they **participated** in the review: they left a non-system comment, submitted a review, approved,
  or requested changes, whether or not they are in the reviewer list.

A reviewer who is neither required nor a participant is not concerned. This is stricter than
ADR-0013, on purpose: an optional review the user never touched is not their work.

### Lanes

Each concerned MR lands in exactly one lane. Four lanes follow the life of the user's own MR; one
holds everyone else's MRs the user reviews. **The author role wins**: an MR the user authored or is
assigned to is placed as theirs, never as a review they owe.

| Lane | As author or assignee | As reviewer or participant |
|---|---|---|
| **Working** | draft, or no reviewers yet | — |
| **Rework** | a reviewer commented or requested changes (phase `NeedsAuthorAction`) | — |
| **Waiting for Reviews** | has reviewers, none asking for rework, not approved | — |
| **Reviewing** | — | any state but approved, draft or not |
| **Approved** | phase `ReadyToMerge` | I approved, whatever the MR's overall state |

A participant outside the reviewer list lands in **Approved** if they approved, otherwise in
**Reviewing**.

Rework covers both GitLab review outcomes a team uses to send work back: a review submitted as
*Comment* (`REVIEWED`) and one submitted as *Request changes* (`REQUESTED_CHANGES`).

### Whose turn it is, inside a lane

Reviewing mixes reviews the user owes with reviews they finished. `AwaitsReviewFrom(username)` tells
them apart: on a non-draft MR the user does not own, they are a required reviewer who has not
started, or the author asked them to review again. Those cards, like the owner's Rework and Approved
cards, need the user (`NeedsAttention`), and the lane layout sorts them to the top of each lane.
No border or colour marks them: the lane and the sort order already say whose turn it is, and a
second coloured outline competed with the selected card's frame.

### Review state comes from GitLab, not from note text

GitLab records each reviewer's state on the MR (`mergeRequestInteraction.reviewState`: `UNREVIEWED`,
`REVIEW_STARTED`, `REVIEWED`, `REQUESTED_CHANGES`, `APPROVED`, `UNAPPROVED`). The GraphQL read fetches
it and lays it over the state derived from discussions (`ApplyReportedStates`):

- `REVIEWED` gives `Commented`, `REQUESTED_CHANGES` gives `ReviewerRequestedChanges`.
- `UNREVIEWED` after a past review gives `ReReviewRequested`: GitLab resets a reviewer to
  `UNREVIEWED` when the author re-requests their review (checked against real MRs).
- The approved-by set stays the authority on approvals.

Discussions still supply what the reported state lacks: timestamps, participants outside the reviewer
list, open threads and round trips. An MR with a reviewer in `RequestedChanges` is never
`ReadyToMerge`; GitLab blocks its merge the same way.

### Participation is read from the discussions

`MergeRequest.Participants` lists the users who commented or approved, whether or not they are
reviewers. The adapters derive it from the same discussion stream as the reviewer states, so both
reads (REST and GraphQL) agree. A reviewer whose state is anything but `NotStarted` has also
participated.

### Column visibility follows the active view

The column-visibility setting lists the columns of the layout on screen: the four phases in the team
view, the five lanes in the point of view. A setting must never be a silent no-op, so each view
owns its own: `filter.phases` and `filter.lanes` in `state.yaml` (`lanes` is optional, an existing
file still loads with every lane shown). Hiding a phase never hides a lane, nor the reverse.

- The settings panel switches its Status strip as soon as "My MRs only" is toggled, keeping both
  choices.
- The header's hidden-columns count reports the active view's hidden columns.
- A hidden lane hides the MRs that land in it for the viewer; a merged MR has no lane and stays.
- `mrboard fetch --filtered` / `--view` and the load view apply the same per-view visibility.

Until this was decided the point of view ignored the phase setting entirely, so no MR was hidden
there and the setting offered columns that were not on screen.

### One owner

`domain.MergeRequest.Concerns`, `LaneFor`, `AwaitsReviewFrom` and `NeedsAttention` hold the rules.
The TUI, `mrboard fetch` (a `lane` field per MR, relative to `current_user`) and any later "view as"
use them; none re-implements them. `NeedsReviewBy` stays separate: it measures review workload for
the load view (ADR-0015), where a reviewer who commented or requested changes still owes a review.

## Considered Options

- **Keep My View as a filter (ADR-0013).** Rejected: phase columns cannot separate "I must review"
  from "my MR waits on others", which is the point of the view.
- **A Needs Review lane and a Waiting on Author lane for reviewers.** Rejected: the turn rarely comes
  back to a reviewer, so Needs Review sat almost always empty while rework hid in a large Working
  lane. One Reviewing lane with whose-turn highlighting keeps five lanes and gives rework its own.
- **Rework only on `REQUESTED_CHANGES`.** Rejected: teams send work back with a *Comment* review far
  more often than with *Request changes*.
- **Derive request changes from its system note text.** Rejected: GitLab exposes the state itself;
  matching note wording is fragile.
- **Any assigned reviewer is concerned (ADR-0013).** Rejected: an optional reviewer who never engaged
  would see MRs that need nothing from them.
- **"Required" counted against the MR's reviewer list.** Rejected: ADR-0016 already defines a
  required approver against the rule's eligible approvers. One meaning is kept across board, load
  view and this view.
- **Reviewer placement wins over author placement.** Rejected: on my own MR, my reviewer entry is
  noise. The author question (is it moving?) is the one I need answered.

## Consequences

- The ME toggle switches the board's layout, not its filter. The header names whose view it is
  ("@user").
- An MR without required approvers reaches `ReadyToMerge` once one reviewer approves and no
  reviewer's comments wait on the author (phase rule 5 in `docs/domain-model.md`, amending
  ADR-0016). GitLab would let it merge with no approval at all; the team's rule is to wait for one.
  Before this, the author's copy stayed in Waiting for Reviews even after every reviewer approved.
- A reviewer who submitted a *Comment* review stays `Commented` until the author re-requests their
  review, even after the threads are resolved: the MR stays in its author's Rework lane until then.
- The GraphQL reviewer selection grows by `mergeRequestInteraction { reviewState }`. The REST read
  has no reported state and keeps the derived one. The board and merged snapshot format version goes
  up, so an old snapshot is a cold cache.
- `mrboard fetch` gains `lane` and `participants`. `docs/fetch-json.md` documents them.
