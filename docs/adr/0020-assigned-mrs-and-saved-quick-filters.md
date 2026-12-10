# 0020 — Assigned MRs and saved quick filters

**Status**: Accepted

## Context

The board lists MRs from its configured sources: the MRs each `type: user` source authored, the
MRs of each `type: group` source, and, with `include_reviewer_mrs`, the MRs a teammate was asked
to review. An MR the current user is *assigned to* but did not author — in a project no group
source covers — appeared nowhere, although the assignee is the MR's owner on the board
(`domain.MergeRequest.Assignee`, ADR-0013).

Separately, the header's two quick scopes did not persist alike: the "me" view (`tab`) was saved
in `state.yaml` as `view_mode`, the sprint filter (`S`) was not, so every launch reset it.

## Decision

### Assigned MRs are a fetch scope, on by default

`mrsvc.FetchOptions.IncludeAssignedMRs` adds the open MRs `current_user` is assigned to, in any
project, to the listing (GraphQL `user.assignedMergeRequests`, REST `assignee_id` as the
fallback). With `MergedSince` set, the merged-since listing covers them too. Nothing is listed
without a `current_user`.

- **They are the board's own MRs, not reviewer-sourced.** They join the primary keys before the
  reviewer listing, so `ReviewerSource` stays false and turning reviewer MRs off never hides one.
- **On by default, stored inverted.** `state.yaml` keeps `exclude_assigned_mrs`, omitted while
  false. A file written before the setting existed, and every zero `AppState`, therefore lists
  assigned MRs; a positive key would read as off on every older file.
- **Changing it fetches.** Unlike reviewer-sourced MRs, assigned MRs are not marked once fetched,
  so the General tab toggle starts a fetch in either direction rather than filtering in place.
- **Like `include_reviewer_mrs`, it is not a header filter** (ADR-0012, "The fetch scope stays
  out"): it lives on the settings General tab, and `mrboard fetch`/`load` take `--assigned-mrs`
  to override it.

### The sprint quick filter is saved

`state.yaml` keeps `sprint_filter` beside `view_mode`; toggling `S` saves it, and launch restores
it while a ticket board is configured. Until the active sprint has been read the filter stays
inert, as it does when the read fails.

`mrboard fetch --filtered` now applies the saved sprint filter, reading the active sprint through
the ticket port; an unreadable sprint leaves it inert with a warning on stderr. `mrboard load` is
scoped to the sprint already and keeps ignoring it.

## Consequences

- A user who is assigned work outside the team's projects sees it on the board without
  configuring another source.
- The `I` (ticket) and `A` (author) quick filters stay session-only: they pin one value from the
  focused card, and restoring one could open the board almost empty.
