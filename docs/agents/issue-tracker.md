# Issue tracker: GitHub Issues

Issues for this repo live in GitHub Issues on `ceffo/mrboard`, accessed with the `gh` CLI. Ids are
`#n`.

## Reading issues

```bash
gh issue list                                  # Open issues
gh issue list --label area:tui                 # Filter by label (or --state, --search)
gh issue list --search 'is:open -is:blocked no:assignee -label:needs-info -label:deferred -label:epic'
                                               # Ready queue: open, unblocked, unclaimed, not parked
gh issue view 12 --comments                    # Full issue: title, labels, body, comments
gh issue list --label needs-info               # Pending questions (also --label question)
```

## Writing issues

```bash
gh issue create --title "..." --body-file body.md --label feature --label priority:low
gh issue edit 12 --add-label risky
gh issue comment 12 --body "text"              # or --body-file - to read from stdin
```

Relations use the GitHub REST API. Both calls take the issue's database id (not its number):

```bash
gh api repos/ceffo/mrboard/issues/<n> --jq .id          # database id of issue <n>

# #12 cannot start until #11 is done
gh api -X POST repos/ceffo/mrboard/issues/12/dependencies/blocked_by -F issue_id=<id of #11>

# make #13 a sub-issue of epic #41
gh api -X POST repos/ceffo/mrboard/issues/41/sub_issues -F sub_issue_id=<id of #13>
```

A merged PR's `Closes #n` line closes its issue; nobody closes a work item by hand. To drop an
issue, close it as not planned: `gh issue close 12 --reason "not planned"`.

## Priority values

`Urgent`, `High`, `Medium`, `Low`, `None` (labels `priority:urgent` … `priority:low`; no label is
None). Default when filing autonomously: `Low`.

## Issue types

Labels `feature`, `bug`, `chore`, `docs`, plus `epic` for a parent issue and `question` for a pending
question. Area labels: `area:domain`, `area:gitlab`, `area:ticket`, `area:config`, `area:cli`,
`area:tui`.

## Process labels

- `needs-info`: cannot start, waiting on the user. The description holds a "## Questions" section,
  each question with the default applied meanwhile.
- `risky`: needs a careful review (see "Review" in [`docs/development.md`](../development.md)).
- `deferred`: parked on purpose; not picked up until the label is removed.
- `epic`: a parent issue whose sub-issues are its slices.

## Lifecycle

An issue is open until its PR merges and closes it. A PR closed unmerged leaves the issue open.

## Slicing

One issue is one PR-sized slice through the layers it needs (domain, port, adapter, CLI, TUI),
citing the ADR section it implements. Split only when a slice is too big for one reviewable PR, and
then along a port boundary. An epic's slices ship with `[skip release]`; see "Releasing" in
[`docs/development.md`](../development.md).

## Triage label mapping

Apply triage roles with `gh issue edit <n> --add-label <label>` / `--remove-label <label>`. See
[`triage-labels.md`](triage-labels.md) for the canonical role-to-label mapping.

## Wayfinding operations

- **Map**: one issue labelled `wayfinder:map` (create the label once with
  `gh label create wayfinder:map`). Its body is the map.
- **Tickets**: sub-issues of the map (create the issue, then attach it with the sub-issues call
  above), each labelled `wayfinder:<research|prototype|grilling|task>`.
- **Claim**: assign the ticket before any work: `gh issue edit <n> --add-assignee @me`.
- **Blocking**: GitHub's native "blocked by" relation (the `blocked_by` call above, with the ticket
  as `<n>` and the blocker's id).
- **Frontier**: open, unassigned children of the map with no open blocker:
  `gh issue list --search 'parent-issue:ceffo/mrboard#<map> no:assignee -is:blocked'`.
- **Resolve**: `gh issue comment` with a pointer to the document holding the decision, then
  `gh issue close <n> --reason completed` (a decision ticket has no PR to close it).
