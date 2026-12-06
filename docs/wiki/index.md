# mrboard wiki

The orchestrator's record of decisions, user preferences and lessons from subagent work.
It is history, not a description of the present: every claim is dated, and claims about
code cite the commit they were true at. When something changes, a new dated claim is
added and the old one is marked superseded; nothing is rewritten in place. Sources
(issues, PRs, transcripts) are cited, never copied.

ADRs in [`../adr/`](../adr/) remain the record of *why* a design was chosen; wiki pages
point at them rather than restating them.

## Decisions

- [q only quits, behind a confirmation](decision-q-key-quits.md) — `q` is never close/back.
- [Discoverability plan](decision-discoverability-plan.md) — #135 fixes, #136 spec, tickets #140–#147.

## Ways of working

- [Delivery workflow](workflow-delivery.md) — one PR per ticket to `main`, merged by the orchestrator when green.
- [Agents dev fleet retired](decision-fleet-retired.md) — fleet, beads and ralph-tui removed.

## User preferences

- [User preferences](user-preferences.md) — how the owner wants agents to work on mrboard.

## Lessons

- [Lessons from subagent runs](lessons.md) — friction and fixes, one dated entry per run.
