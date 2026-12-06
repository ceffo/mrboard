# 0018 — Changelog entries

**Status**: Accepted. Supersedes the "`CHANGELOG.md` stays curated by hand" practice in
[ADR-0011](0011-auto-release-on-merge.md); keeps its rule that entry text is written by an
agent, never generated from commit subjects.

## Context

ADR-0011 made every `feat` and `fix` merge publish a release, and left the changelog to
a hand-run `/write-changelog` workflow. Nothing ran it. `CHANGELOG.md` stopped at 0.23.1
while releases went on to 0.34, and the GitHub release notes are goreleaser's list of
commit hashes and subjects, which describe the code and not what a user can now do.

Users need a record of what changed, and the app wants to show it offline (a What's new
tab bundled into the binary). That needs one source of truth that a program can read, that
is written while the change is fresh, and that stays correct without anyone remembering a
second step after merging.

## Non-goals

- **No generation from commit subjects or PR bodies.** A subject says what the diff does
  (`refactor(tui): …`). A changelog sentence says what the user gets. Only the author of
  the change can write the second, so the author writes it.
- **No release-note editing after the merge.** The sentence is reviewed in the PR diff,
  next to the code it describes, and is not touched again.
- **No changelog decisions in the builder.** Which PRs need an entry, and how release
  notes are published, belong to the CI gate and the release workflow, not to the package
  that turns entries into releases.

## Decision

### One small file per change, named after the branch

An agent opening a PR adds `changes/<branch>.yml`, with slashes in the branch name turned
into dashes (`feat/filters` → `changes/feat-filters.yml`). The branch name is already
unique among open PRs, so two PRs never write the same file and never conflict on a
shared list. The contract:

```yaml
kind: added        # added | changed | fixed | faster | removed
text: Filter the board by the selected MR's author (`A`) or Jira ID (`I`).
keys: [A, I]       # optional: key labels this entry introduces
version: v0.21.0   # optional: pins the release; used for backfill
```

- `kind` and `text` are required; an unknown kind or an empty text fails the build with a
  message naming the file. Unknown fields fail too, so a mistyped `keyz:` is caught
  rather than silently ignored.
- `text` is one sentence for a user, with key names in backticks.
- `keys` lists the labels the entry introduces, so the app can flag those keys. It plays no
  part in the markdown.

### The release is the first tag containing the commit that added the file

An entry is never given a version by hand. Its release is the first release tag whose
history contains the commit that added its file, and an entry no tag contains yet goes
under **Unreleased**.

This is what makes the rest of the pipeline free of bookkeeping:

- **`[skip release]` merges roll forward.** A PR merged under `[skip release]`, or with a
  non-releasing type, produces no tag at its own commit. The first tag containing it is
  whichever release ships next, so an epic delivered over several PRs is announced as a
  whole by the release that finally ships it.
- **Nothing is edited after a release.** The tag *is* the assignment. No version number is
  written into a file, so no commit has to follow the release.
- **A local build is honest.** Entries added on the branch under test have no tag, so they
  show as Unreleased.

A pinned `version` overrides containment. It exists for backfill: entries converted from
history are added by one commit but belong to many past releases. A pinned version need
not have a tag yet.

Tag containment needs the tags and full history. A shallow clone attributes every entry
to the wrong tag, so any workflow that builds the changelog must fetch both.

### No bot commits to `main`

The release's entries could instead be written into `CHANGELOG.md` by CI after a release.
That needs a workflow pushing a commit to protected `main`: a privileged token that bypasses
the "No direct commit" ruleset, and a push that can re-trigger `release-on-merge.yml`
(ADR-0011 already works around GitHub's recursion guard for tags). Tag containment removes
the need. The changelog is a pure function of the entry files and the tags, computed when
it is wanted: for a release's notes, for the binary, or locally with `just changelog`.

### A pure builder, and a thin generator

`internal/domain/changelog` is stdlib-only and owns every rule above.

- **Input**: the parsed entries and a `Tags` value, plain data holding each entry's first
  containing tag and each tag's date. It never runs git.
- **Output**: releases, newest first by version number (not by date or string, so `v0.10.0`
  sorts above `v0.9.0`), Unreleased on top. Entries are ordered by kind
  (added, changed, fixed, faster, removed) then by file name, so output does not depend on
  the order they were read in.
- **Renderers**: one release's notes, the full changelog as markdown, and the JSON form
  the TUI will bundle.

`internal/adapters/changelogadpt` parses the YAML and asks git. `cmd/changelog` is the
thin command on top, run through `just changelog`. It is a separate command rather than a
`mrboard` subcommand because the build embeds its JSON output into the `mrboard` binary:
generating that file with the binary it feeds would be circular.

## Consequences

- `CHANGELOG.md` is no longer maintained by hand. The bundle, the release notes and
  `just changelog` replace it. Pointing the README at them, backfilling 0.10 onward,
  publishing the notes (`release.yml` runs `just release-notes` and hands the result to
  goreleaser) and gating PRs on an entry (`.github/workflows/changelog-gate.yml`, rule in
  `scripts/next-version.sh --needs-entry`) landed together with the removal of the file.
  History before 0.10 stays in git history only.
- Every user-facing PR carries a second small file. The review is where the sentence is
  checked.
- Entry files are never deleted: they are the history, and removing one removes a line
  from an old release.
- Attribution depends on history. Rewriting `main` or deleting a tag moves entries to
  other releases.
