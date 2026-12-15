# 0021 — Phase and reviewer timers

**Status**: Accepted

## Context

The board shows how long someone has been waited on, and `mrboard fetch` reports `time_in_phase`.
No ADR defined either; `docs/domain-model.md` held the only rules, and they were wrong in places:

- `time_in_phase` was computed from `WaitingSince`, which does not exist for a draft or a ready MR.
  Those printed the time since year 1 (`296y 6mo`).
- GitLab writes one note for several people (`requested review from @a, @b, and @c`). Only
  single-name notes were read, so most reviewers' timers fell back to the MR's creation.
- A reviewer who had not started waited from their *first* request, so being asked again did not
  restart the timer. Becoming an approver was not considered at all.
- A re-request was missed when the author had resolved the reviewer's threads before asking again,
  which is the usual order.
- `NonDraftSince` was specified but never set, so time spent as a draft counted as time in review.

## Decision

### A timer measures one person waiting for another

A review goes in rounds. The author waits for the approver to review: to approve, or to leave
comments. If they left comments, the approver waits for the author to act on them and ask again. A
timer is the idle time of the current turn, so it starts when the turn passed to the person being
waited on, and new feedback starts the author's turn again.

Nobody waits for the review of a draft: a reviewer's timer is empty while the MR is a draft, and a
request made during it counts from when the MR left draft.

| Who or what | Timer starts at |
|---|---|
| Reviewer, not started or asked to re-review | their latest review request, or the loss of their approval (withdrawn, or reset by a push) if later; the MR's creation when neither is recorded |
| Approver, in those same states | the same, or the moment they became an approver if that is later |
| Reviewer who commented or requested changes | their latest comment or submitted review, resolved threads included |
| MR in Draft | the last time it was marked as a draft, or its creation |
| MR in Needs Review | the latest re-request among reviewers asked to re-review, or when it left draft (its creation if it never was one) if later |
| MR in Needs Author Action | the latest review among the reviewers waiting on the author |
| The MR's own age (`time_open`, the card's top right corner, the age sort) | when it last became a draft or last left draft; its creation if never toggled |
| MR in Approved | the last approver's approval; with no designated approvers, the first approval. Never before the MR left draft |

`MergeRequest.PhaseSince` picks the MR-level row, and `time_in_phase` is the time since then. It is
`null` when unknown (an approval whose note was not read) and for a merged MR.

Who sees a timer is unchanged: a basic reviewer's wait is recorded but not shown
(`docs/tui-conventions.md`).

### Facts are stored, timers are derived

A reviewer's final state depends on discussions, on the state GitLab reports (ADR-0017) and on the
approval rules (ADR-0016), which are read at different times. `ReviewerInfo` therefore keeps
`ReviewDueSince`, `ReviewedAt` and `ApproverSince`, and `MergeRequest.DeriveTimes` computes every
timer from them once the state is final, including on a snapshot cache hit.

### Becoming an approver is dated by the ledger, else by observation

GitLab records no time for an approval-rule change: no system note, no resource event (ADR-0014),
and no timestamp on the rule. mrboard dates it from two sources:

1. **The approver ledger** (ADR-0014), when the MR has one. `domain.ApproversSince` replays its
   entries: a person became an approver at the creation time of the note that added them. Every
   instance reads the same notes, so everyone sees the same time. Entries are written only with
   `announce_approver_changes` on.
2. **Comparing reads** (`MergeRequest.TrackApprovers`), otherwise. Someone who was not an approver at
   the previous read and now is became one *now*; the date is kept in the snapshot. It is late by up
   to one refresh interval while the board runs, by as long as the board was closed otherwise, and
   each user's snapshot observes on its own. `mrboard fetch` reads the board's snapshot and never
   writes it, and `--cold` has no previous read.

When both exist the later one wins: a promotion observed after the last entry is one the ledger
missed. Someone neither source saw become an approver has no date, and their review request is used,
which is right when both were set together.

A ledger's first entry has no predecessor to compare with, so it carries the set it replaced on its
own line inside the block (`<!-- mrboard:approvers-prior set=a,b -->`), which earlier versions skip.
An instance that merely *found* the set leaves the line out: its note says when someone opened their
board, and dating approvers from it would erase the wait before that.

### A re-review needs an earlier review, not an open thread

A request makes a reviewer `ReReviewRequested` when they had already commented, submitted a review
or approved, whether or not their threads are resolved since. `RoundTripCount` follows the same
definition: it counts requests to someone who had already reviewed, so assigning reviewers is no
longer a round trip, and asking several people at once is one.

### Ledger notes are not reviews

The approver ledger (ADR-0014) is written as the user running mrboard. Its notes are skipped, so
announcing a change does not make a reviewer look like they commented.

## Consequences

- The MR's age restarts whenever it enters or leaves draft, so the age colours say how long it has been
  in that state. `created_at` is not in the JSON; nothing shows the age since creation any more.
- `diffGQLStage` refetches an MR whose snapshot lacks the draft time (ADR-0005). The first fetch
  after the upgrade is therefore a full one, which also replaces timers computed by the old rules.
- Matching note wording is needed for times even where ADR-0017 avoids it for states. A note GitLab
  rewords degrades to the fallback time, not to a wrong state.
- Needs Review and Needs Author Action are dated by their latest hand-over, not by a replay of the
  phase.

## Alternatives considered

- **Write ledger entries with announcements off.** Every note emails the MR's participants, so it
  stays behind the setting that already says so.
- **Use the reviewers endpoint's `created_at`.** It costs a request per MR and dates the first
  assignment, not a re-request.
- **Replay every event to find the phase change.** Past approval rules and thread resolutions are
  not readable, so the replay could disagree with the live phase.
