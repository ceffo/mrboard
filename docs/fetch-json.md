# `mrboard fetch` JSON — field reference

`mrboard fetch` prints a JSON array of merge requests on stdout, so scripts can consume mrboard
instead of mrboard growing features. This page lists every key of that array. The source of truth
is the `mrJSON` struct in `internal/cmd/mrboard/fetch.go`; a change to it updates this page in the
same commit (see the parity rule in [AGENTS.md](../AGENTS.md)).

This is a field reference only. It makes no stability or versioning promise.

Which MRs appear and how their values are derived follows the TUI (the parity rule); this page
covers only the shape.

## Output shape

- The top level is always an array: `[]` when there are no MRs, never `null`.
- Every object carries every key below, in this order. A key is never omitted, except `size_files`
  (see [Verbose only](#verbose-only)).
- Errors and diagnostics go to stderr, never to stdout.

## Keys

| Key | Type | Meaning |
| --- | --- | --- |
| `id` | number | GitLab's global MR id. |
| `iid` | number | The MR's number inside its project (the `!412` in the UI). |
| `project_path` | string | Full project path, e.g. `group/subgroup/repo`. |
| `title` | string | MR title. |
| `web_url` | string | URL of the MR in GitLab. |
| `head_sha` | string | SHA of the MR's head commit. |
| `updated_at` | string | GitLab's last-update time, RFC 3339 (local UTC offset). |
| `phase` | string | One of `draft`, `needs_review`, `needs_author_action`, `ready_to_merge`, `unknown`. |
| `author` | string | Author's GitLab username. |
| `reviewer_states` | array of reviewer | One entry per reviewer; `[]` when the MR has none. |
| `approvals_required` | number | Count of reviewers with `is_approver: true`; `0` when no approvers are designated. Optional approvals (a rule needing fewer approvals than it has members) are not counted. |
| `time_in_phase` | string or `null` | Display text for how long the MR has been in its `phase`, e.g. `3h 12m`, `< 1m`, `2mo 4d`; when each phase starts is in [ADR-0021](adr/0021-phase-and-reviewer-timers.md). `null` for a merged MR and when the start is unknown. |
| `time_open` | string | Same format, since the MR last became a draft or last left draft; since its creation if it was never toggled. |
| `merged_at` | string or `null` | `null` for an open MR; RFC 3339 for a merged one. Merged MRs only appear with `--merged-since`. |
| `round_trips` | number | How many times the MR bounced between reviewer and author (review requests sent to someone who had already reviewed). `0` when none. |
| `participants` | array of participant | Everyone who commented on, approved or requested changes to the MR, reviewer or not, sorted by username; `[]` when none. |
| `roles` | array of string | The user's connection to the MR; see [Keys relative to `current_user`](#keys-relative-to-current_user). `[]` when none. |
| `lane` | string or `null` | The MR's lane in the user's point of view; see below. `null` when the MR does not concern the user. |
| `needs_attention` | boolean | `true` when the ball is in the user's court; see below. `false` otherwise. |
| `needs_my_review` | boolean | `true` when the user is expected to review the MR; see below. `false` otherwise. |
| `review_size` | number or `null` | Changed lines counted toward review size after the configured exclusions. `null` when the MR's diff stats are unknown. |
| `size_bucket` | string | One of `S`, `M`, `L`, `XL`, or `?` when `review_size` is `null`. |

`time_in_phase` and `time_open` are for display; they are not parseable durations. Use
`updated_at` and `merged_at` for machine-readable times.

### `reviewer_states` entries

| Key | Type | Meaning |
| --- | --- | --- |
| `username` | string | Reviewer's GitLab username. |
| `state` | string | One of `not_started`, `commented`, `re_review_requested`, `approved`, `requested_changes`, `unknown`. |
| `is_approver` | boolean | `true` when the reviewer is a required approver of the MR: a member of an approval rule that needs every member's approval, or of `approvers_mrboard` ([ADR-0016](adr/0016-required-approvers.md)). `false` otherwise, including for a member of a rule needing only some of its members (1 of 5) and for a member GitLab does not let approve this MR (an author or committer, when the project prevents their approval). |
| `waiting_since` | string or `null` | When `state` began, RFC 3339: for `not_started` and `re_review_requested`, the latest review request, or becoming an approver or the MR leaving draft if later (`null` while it is a draft); for `commented` and `requested_changes`, the latest review. `null` for `approved` and when unknown. The TUI shows it for approvers only while the review is theirs to do. |

### `participants` entries

| Key | Type | Meaning |
| --- | --- | --- |
| `username` | string | Participant's GitLab username. |
| `approved` | boolean | `true` when their approval currently stands. `false` for a commenter, and for an approval since revoked. |

Comments in resolved threads count: resolving a thread does not undo taking part.

## Keys relative to `current_user`

`roles`, `lane`, `needs_attention` and `needs_my_review` are computed for the `current_user` set in
the mrboard config ([docs/configuration.md](configuration.md)). With no `current_user`, `roles` is
`[]`, `lane` is `null` and both booleans are `false` on every MR.

`roles` lists, in this fixed order, each of:

- `author` — the user authored the MR.
- `assignee` — the user is the MR's assignee.
- `reviewer` — the user is in the reviewer list, in any state, required or not.
- `participant` — the user is in `participants`.

`lane` places the MR in the user's point of view ([ADR-0017](adr/0017-point-of-view-mode.md)). The
MR concerns the user when they are its author or assignee, a **required reviewer** (a reviewer with
`is_approver: true`, or the MR's only reviewer), or a participant. Otherwise `lane` is `null`. When
the user is author or assignee, that role decides the lane:

| `lane` | As author or assignee | As reviewer or participant |
| --- | --- | --- |
| `working` | `phase` is `draft`, or the MR has no reviewers | — |
| `rework` | `phase` is `needs_author_action`: a reviewer commented or requested changes | — |
| `waiting_for_reviews` | `phase` is `needs_review` with at least one reviewer | — |
| `reviewing` | — | any `state` but `approved`; a participant outside the reviewer list who has not approved |
| `approved` | `phase` is `ready_to_merge` | `state` is `approved`, or a participant whose approval stands |

`needs_attention` is `true` when the user's review is awaited (a non-draft MR where their `state`
is `re_review_requested`, or `not_started` as a required reviewer), or when they are author or
assignee and `lane` is `rework` or `approved`.

`needs_my_review` is `true` when the MR is open (`merged_at` is `null`), not a `draft`, and the
user's own `reviewer_states` entry has:

- `is_approver: true`, in any `state` except `approved`; or
- `state` `commented`, `requested_changes` or `re_review_requested`.

It measures review workload for the load view ([ADR-0015](adr/0015-review-load-view.md)), not
the point of view: a reviewer who commented or requested changes still owes a review. A user
eligible under an approval rule but absent from `reviewer_states` gets `false`. It differs from
`needs_attention`: it counts `commented` and `requested_changes`, and counts `not_started` only for
an approver.
An approver who has already approved gets `false`.

## Sprint filter with `--filtered`

`--filtered` applies the sprint filter saved in `state.yaml` (`sprint_filter`, toggled with `S`),
reading the active sprint as the board does ([ADR-0020](adr/0020-assigned-mrs-and-saved-quick-filters.md)).
A sprint that cannot be read leaves it inert and warns on stderr.

## Column visibility with `--filtered` / `--view`

`--filtered` and `--view` apply the column-visibility setting saved in `state.yaml`, as the board
does ([ADR-0017](adr/0017-point-of-view-mode.md)). Each view keeps its own: `--view all` applies the
saved `filter.phases` and keys the MR's `phase`; `--view mine` applies `filter.lanes` and keys the
MR's `lane`. The other view's setting is ignored, never applied. A merged MR has neither and is
never hidden by it. Without a `current_user`, `--view mine` falls back to the all view and applies
`filter.phases`.

Both maps are keyed by position, not name, as `state.yaml` stores them: phases 0 to 3 (`draft`,
`needs_review`, `needs_author_action`, `ready_to_merge`) and lanes 0 to 4 (`working`, `rework`,
`waiting_for_reviews`, `reviewing`, `approved`), each mapped to `true` (shown) or `false` (hidden).

## Filtering with `--needs-my-review`

`mrboard fetch --needs-my-review` keeps only the MRs whose `needs_my_review` is `true`, in their
output order. The output is still an array (`[]` when none match). It is applied after
`--filtered` / `--view`, so `--view all --needs-my-review` filters the board's "all" view. Without
a `current_user` it fails before fetching: exit status `1`, nothing on stdout, and an error on
stderr naming `current_user`.

## Verbose only

With `--verbose`, an MR of known size gains one more key, `size_files`. It is the only key that can
be absent, and it is outside the field set above: it is absent without `--verbose` and when
`review_size` is `null`.

| Key | Type | Meaning |
| --- | --- | --- |
| `size_files.counted` | array of file | Files counted toward `review_size`; `[]` when none. |
| `size_files.excluded` | array of file | Files left out by the size exclusions; `[]` when none. |

A file is `{"path": string, "additions": number, "deletions": number}`.

## Exit status and stderr

| Outcome | Exit status | stdout | stderr |
| --- | --- | --- | --- |
| MRs fetched, no errors | `0` | JSON array | empty |
| No MRs, no errors | `0` | `[]` | empty |
| Partial result: MRs fetched, some fetch errors | `0` | JSON array of the MRs fetched | one error line per error |
| Total failure: no MRs, at least one fetch error | `1` | empty | one error line per error, then the final failure message |
| Bad flag, config, state or snapshot load failure, or `--needs-my-review` without `current_user` | `1` | empty | the error message |

Each fetch error line starts with the fixed prefix `mrboard: fetch error: `, followed by the
error text. A partial result has no separate exit code: a caller that must detect one looks for
that prefix on stderr. `[]` with status `0` means no MRs matched (none fetched, or none left after
`--needs-my-review`); a total failure never prints `[]`.
