# Development

Everything a contributor needs. The [README](../README.md) is for people *using* mrboard.

## Documentation map

| | |
| --- | --- |
| [configuration.md](configuration.md) | Every config key, defaults, env vars, troubleshooting |
| [theme-format.md](theme-format.md) | Writing a custom theme |
| [keybindings.md](keybindings.md) | How bindings are declared and registered |
| [keybindings-reference.md](keybindings-reference.md) | Every key per context, generated from the keymap (`just keybindings-docs`) |
| [architecture.md](architecture.md) | Package boundaries, data flow, dependency rules |
| [domain-model.md](domain-model.md) | Phase rules and the reviewer state machine |
| [tui-conventions.md](tui-conventions.md) | TUI file structure and widget rules |
| [clean_architecture.md](clean_architecture.md) | The ports-and-adapters principles this follows |
| [adr/](adr/) | Why things are built the way they are, one record per decision |

`AGENTS.md` at the repo root (symlinked as `CLAUDE.md`) is the working agreement: quality
gates, test conventions, and the non-negotiable architecture rules.

## Commands

```bash
just check                    # fmt + lint + build + test + release-script self-test
just generate                 # regenerate mocks from .mockery.yml
just keybindings-docs         # regenerate docs/keybindings-reference.md after changing a key
just demo-run                 # launch the board against the demo dataset
just demo                     # re-record the GIF from the working tree
just demo-release v0.13.0     # re-record it from a clean checkout of a tag
```

CI runs `just check-ci` — the same gate, except it fails on unformatted code instead of
reformatting it. golangci-lint and mockery are `go.mod` tool directives, so there is
nothing to install beyond the Go toolchain; `just tools-update` takes the newest release
of each.

Use `demo-release` for the committed GIF: the version in the footer is stamped at build
time, so recording from the working tree labels the frame `-dirty`. Both need
[vhs](https://github.com/charmbracelet/vhs).

## Branching

`main` is protected. Start from a branch named `type/short-kebab-description`, where
`type` is the conventional-commit type of the work.

## Releasing

Merging a PR into `main` releases it. The squashed commit subject — the PR title — picks
the bump:

| PR title | Bump | Release |
| --- | --- | --- |
| `feat(tui): …` | minor | yes |
| `fix`, `perf`, `refactor`, `revert` | patch | yes |
| `build`, `chore`, `ci`, `docs`, `merge`, `release`, `style`, `test`, `wip` | none | no |
| `… [skip release]` | skip | no |
| any other type, or a subject that is not a conventional commit | unknown | no, with a warning on the run |

A `!` breaking marker bumps the minor, not the major — `v1.0.0` is only reachable through
`just release major`.

The last two rows are separate on purpose: `none` is a deliberate non-releasing merge,
`unknown` is usually a mistyped title. Both stop the release, but `unknown` annotates the
workflow run so an unreleased merge does not pass unnoticed. Check a title before merging
with:

```bash
just release-preview "feat(tui): add a column"
# level=minor
# version=v0.14.0
# entry_required=yes
#
# Release notes:
#
# ### Added
# - …
```

It also prints whether the title needs a [changelog entry](#changelog-entries) and the
entries that release would publish, as its notes.

See [adr/0011](adr/0011-auto-release-on-merge.md) for the full rationale.

### Changelog entries

A PR that changes what a user sees adds one file, `changes/<branch>.yml` (slashes in the
branch name become dashes), holding one sentence for a user:

```yaml
kind: added        # added | changed | fixed | faster | removed
text: Filter the board by the selected MR's author (`A`) or Jira ID (`I`).
keys: [A, I]       # optional: key labels this entry introduces
version: v0.21.0   # optional: pins the release, for backfill only
```

An entry belongs to the first release tag containing the commit that added it, so nobody
writes a version. Entries no tag contains show under **Unreleased**. Print the changelog
built from the files in the repo with:

```bash
just changelog                      # full changelog as markdown, back to 0.10
just changelog --notes v0.35.0      # one release's notes
just changelog --unreleased         # entries no release tag contains yet
just changelog --format json        # the form the binary will bundle
```

**The entry is required.** A PR whose title type is `feat`, `fix` or `perf` must add an
entry file, or its title must contain `[no changelog]`. `refactor`, `chore`, `docs`, `test`,
`build` and `ci` are exempt. The `Changelog gate` workflow
(`.github/workflows/changelog-gate.yml`) enforces it on every PR, and re-checks when the
PR is retitled. It reads the type from `scripts/next-version.sh --needs-entry`, the script
that owns type → bump, and also fails on any invalid entry (unknown kind, empty text),
with a message naming its file. Run it locally with
`just changelog-gate "<title>" origin/main`.

**Release notes.** `release.yml` runs `just release-notes <tag>` and hands the file to
goreleaser, so a GitHub release's notes are that tag's entries grouped by kind, or
"No user-facing changes." when it has none. goreleaser's commit-list changelog is off. Any
workflow that builds the changelog must check out full history and tags: on a shallow
clone every entry is attributed to the wrong tag.

**`CHANGELOG.md` is gone.** It is not hand-maintained any more; read the
[GitHub releases](https://github.com/ceffo/mrboard/releases) or run `just changelog`. The
history from 0.10 on was converted into entries pinned to their release; earlier releases
remain in git history. Entry files are never deleted. See
[adr/0018](adr/0018-changelog-entries.md).

### Epics

An epic's slices ship with `[skip release]` so a half-built feature does not release on its own.
The epic's **last** PR drops `[skip release]` and takes the type of the highest bump among the
epic's skipped PRs: `feat` if any of them was a `feat` (minor), else `fix` (patch). If that last PR
is docs-only, its title still takes that type, so finishing the epic always publishes its release.

## Pull requests

A PR body has a **What changes for you locally** line (dev commands, ports, tools, local data,
one-off steps; or "nothing"), a `Closes #n` line, and the `just release-preview` level and version
for the title. A `feat`, `fix` or `perf` PR also adds its [changelog entry](#changelog-entries).
`Check` (`.github/workflows/check.yml`) runs `just check-ci` on every PR, stacked
ones included; run it locally to reproduce.

## Running the app without real data

`mrboard --demo` runs against an in-memory dataset and never reads the real config or reaches
GitLab or Jira. For a headless TUI check, `agent-tui run scripts/demo-tui.sh [dataset]`. Datasets
are the YAML files in `internal/adapters/demoadpt/fixture/`
([adr/0006](adr/0006-demo-mode.md)); add a fixture when a check needs data the existing ones lack.
`./bin/mrboard --demo <subcommand>` works for the CLI (`fetch`, `load`).

`MRBOARD_DEMO_NO_JIRA=1` clears the demo's Jira board and nothing else, so the "unavailable because
a setting is missing" paths (the `S` sprint filter, dimmed help rows with their reason) can be
checked headless: `MRBOARD_DEMO_NO_JIRA=1 just demo-run`, or
`agent-tui run env MRBOARD_DEMO_NO_JIRA=1 "$PWD/scripts/demo-tui.sh"`.

## Review

A change needs a careful review when it touches: the fetch path (`gitlabadpt` stages, `pkg/gitlab`
queries and their batch sizes); GitLab writes (reviewers, approvers, notes, description, undraft);
a persisted format (`state.yaml`, snapshot); a port interface in `internal/domain/service/*svc` or
`internal/domain`; the config schema; reviewer-state, phase, attention or review-load derivation;
or a wide refactor. Docs, tests-only changes, TUI copy and styles and small local refactors do not.

Checklist, in priority order:

1. Correctness of the derived review state (reviewer state machine, phase, attention, review size
   and load) against [domain-model.md](domain-model.md) and the ADR section the change builds.
2. Data safety: GitLab writes are deltas on live state; existing `state.yaml` and snapshot files
   still load; no cache serves data its key no longer describes.
3. Port contracts and `mrboard fetch` parity; partial results stay valid (MRs alongside errors).
4. Architecture and layering: import rules, vendor naming, widget structure, keys and styles in
   their one file.
5. Tests prove the criteria and would fail on the old code.

Severity: critical is a write that can drop a reviewer or approver, or a change that makes an
existing state or snapshot file fail to load; high is a wrong reviewer state, phase or review size
on the board, broken `fetch` parity, or a fetch that multiplies API calls per refresh; medium is a
hard-rule violation with no user-visible effect, or an acceptance criterion with no test.
