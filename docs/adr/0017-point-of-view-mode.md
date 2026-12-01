# ADR-0017: My View Is a Point of View With Its Own Lanes, Not a Filter

**Status**: Accepted. Supersedes ADR-0013 (My View visibility and attention).

## Context

My View was a filter over the phase board: it hid MRs that did not concern the user and kept the
global phase columns (Draft, Needs Review, Needs Author Action, Approved). Those columns describe the
MR, not the user's relation to it, so the view could not answer the questions it exists for:

1. What reviews are required of me?
2. Which of my MRs wait for review?
3. Which of my MRs are in progress or need rework?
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
- they **participated** in the review: they left a non-system comment, approved, or requested changes,
  whether or not they are in the reviewer list.

A reviewer who is neither required nor a participant is not concerned. This is stricter than
ADR-0013, on purpose: an optional review the user never touched is not their work.

### Lanes

Each concerned MR lands in exactly one lane. **The author role wins**: author or assignee placement
applies before reviewer placement, so an MR the user owns is never shown as a review they owe.

| Lane | As author or assignee | As reviewer or participant |
|---|---|---|
| **Working** | draft; no reviewers; or a reviewer commented or requested changes | — |
| **Needs Review** | — | my state is `NotStarted` (required reviewers only) or `ReReviewRequested`, on a non-draft MR |
| **Waiting for Reviews** | non-draft, has reviewers, none commented or requested changes, not approved | — |
| **Waiting on Author** | — | I commented or requested changes and no re-review was requested; or the MR is a draft |
| **Approved** | phase `ReadyToMerge` | I approved, whatever the MR's overall state |

A participant outside the reviewer list lands in **Approved** if they approved, otherwise in
**Waiting on Author**.

### "Request changes" is a reviewer state

GitLab's *request changes* review state becomes `ReviewerRequestedChanges`. It puts the global phase
in `NeedsAuthorAction` like a comment does. It is also one of the states that lands the author's
MR in Working. Rework becomes something the reviewer states, not something inferred from a comment.
An MR with a reviewer in this state is never `ReadyToMerge`.

### Participation is read from the discussions

`MergeRequest.Participants` lists the users who commented, approved or requested changes, whether
or not they are reviewers. The adapters derive it from the same discussion stream as the reviewer
states, so both reads (REST and GraphQL) agree.

### One owner

`domain.MergeRequest.Concerns(username)` and `domain.MergeRequest.LaneFor(username)` hold the rules.
The TUI, `mrboard fetch` (a `lane` field per MR, relative to `current_user`) and any later "view as"
use them; none re-implements them. `NeedsAttention` (the card highlight) derives from `LaneFor`: the
Needs Review lane, or the owner's MR when reviewers commented or it is approved. `NeedsReviewBy` stays
separate: it measures review workload for the load view (ADR-0015), where a reviewer who commented or
requested changes still owes a review.

## Considered Options

- **Keep My View as a filter (ADR-0013).** Rejected: phase columns cannot separate "I must review"
  from "my MR waits on others", which is the point of the view.
- **Reviewers I commented on go in Waiting for Reviews.** Rejected: that lane would mix my MRs with
  other people's, and the ball is with their author, not a reviewer.
- **Any assigned reviewer is concerned (ADR-0013).** Rejected: an optional reviewer who never engaged
  would see MRs that need nothing from them.
- **"Required" counted against the MR's reviewer list.** Rejected: ADR-0016 already defines a
  required approver against the rule's eligible approvers. One meaning is kept across board, load
  view and this view.
- **Reviewer placement wins over author placement.** Rejected: on my own MR, my reviewer entry is
  noise. The author question (is it moving?) is the one I need answered.

## Consequences

- The ME toggle switches the board's lane function, not its filter. The header names whose view it
  is ("viewing as @user").
- An MR without required approvers never reaches `ReadyToMerge` (phase rule 2 in
  `docs/domain-model.md`), so the author's copy stays in Waiting for Reviews even when every reviewer
  approved. The reviewers who approved see it in Approved.
- Reading `Participants` and the request-changes state touches both adapters' discussion and
  reviewer queries. The board and merged snapshot format version goes up, so an old snapshot is a cold cache.
- `mrboard fetch` gains `lane` and `participants`. `docs/fetch-json.md` documents them.
