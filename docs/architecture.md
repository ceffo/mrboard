# Architecture

## Package dependency rules

Ports-and-adapters (hexagonal) layout. Dependency arrows point inward — outer layers depend on
inner abstractions, never the reverse.

```mermaid
graph TD
    A["cmd/mrboard/main.go"] --> B["internal/cmd/mrboard<br>Cobra commands; boots core, launches TUI"]
    B --> C["internal/core<br>composition root"]
    C --> D["internal/config"]
    C --> E["pkg/gitlab<br>REST + GQL client"]
    C --> F["internal/adapters/gitlabadpt<br>implements mrsvc.MergeRequestSource"]
    C --> J["internal/adapters/jiraadpt<br>implements ticketsvc ports"]
    C --> K["internal/adapters/teamsnotify<br>implements domain.Notifier"]
    C --> M["internal/adapters/githubadpt<br>implements updatesvc.UpdateChecker"]
    B --> G["internal/tui<br>Bubble Tea; the only layer building charmbracelet UI"]
    G --> H["internal/domain/service/mrsvc<br>ports owned by business layer"]
    G --> L["internal/domain/service/ticketsvc<br>ports owned by business layer"]
    G --> N["internal/domain/service/updatesvc<br>ports owned by business layer"]
```

| Package | Import constraint |
| --- | --- |
| `internal/domain` | stdlib only — zero non-stdlib imports |
| `internal/domain/service/mrsvc` | port interfaces; imports only `internal/domain` |
| `internal/domain/service/ticketsvc` | port interfaces; imports only `internal/domain` |
| `internal/domain/service/updatesvc` | port interfaces only; imports only stdlib |
| `pkg/gitlab` | REST + GQL client; imports only stdlib + `net/http` libs |
| `pkg/github` | unauthenticated REST client for GitHub releases; imports only stdlib + `net/http` |
| `internal/adapters/gitlabadpt` | implements `mrsvc`; imports `pkg/gitlab` + `internal/domain` |
| `internal/adapters/jiraadpt` | implements `ticketsvc` via `pkg/jira`, disk-cached |
| `internal/adapters/teamsnotify` | implements `domain.Notifier` for Microsoft Teams |
| `internal/adapters/githubadpt` | implements `updatesvc.UpdateChecker` via `pkg/github`, disk-cached; see adr/0010 |
| `internal/adapters/statestore` | implements `domain.StateStore`; stdlib + file I/O |
| `internal/adapters/snapshotstore` | implements `domain.SnapshotStore`; stdlib + file I/O |
| `internal/adapters/demoadpt` | implements every driven port from an embedded fixture; see adr/0006 |
| `internal/core` | composition root; no TUI imports |
| `internal/selfupdate` | the fixed command that upgrades an installed binary; used by the TUI and `--update` |
| `internal/tui` | charmbracelet v2; depends on `mrsvc`/`ticketsvc`/`updatesvc` interfaces, never on adapters |

`internal/tui` depends on `mrsvc.MergeRequestSource` (the port), not on any adapter directly.
This keeps every backend swappable and makes the TUI fully unit-testable with generated mocks.

The same rule applies to every other vendor integration (JIRA, Teams, ...), not just GitLab: a
concrete vendor name may appear as a Go identifier only inside that vendor's own adapter package,
in `internal/domain` (shared business rules that legitimately encode a vendor's data shape, e.g.
`domain.ExtractJiraID`), and in `internal/core` (the composition root, which must name concrete
adapters to construct them). Service ports (`internal/domain/service/*svc`) and `internal/tui`
name the capability, not the vendor — see AGENTS.md rule 7 for the full statement and exceptions
(config schema, user-visible display text).

## Data flow

```mermaid
graph TD
    A["cmd/mrboard/main.go"] --> B["config.Load()<br>reads mrboard.yaml: XDG default,<br>./mrboard.yaml, or --config path"]
    B --> C["core.New(ctx, cfg)<br>wires logger, pkg/gitlab.Client, gitlabadpt,<br>jiraadpt, teamsnotify, statestore, snapshotstore"]
    C --> D["tui.New(ctx, cfg, core.MRSource, ...)"]
    D --> E["tea.NewProgram(model).Run()"]
```

On startup the TUI boots from `domain.SnapshotStore.Load()` (see
`docs/adr/0005-incremental-fetch-and-selection-identity.md`): a warm cache renders the board
immediately, fully interactive, at any age, while a `FetchAllCmd` runs in the background. A cold
cache (nothing to load) is the only case that shows the loading state. `FetchAllCmd` calls
`MergeRequestSource.FetchAll(ctx, mrsvc.FetchOptions{Previous: m.allMRs, ...})`, passing the
current in-memory snapshot so `gitlabadpt` can diff `UpdatedAt` and the live approved-reviewer set
— `UpdatedAt` alone is not a reliable signal for approvals, see docs/adr/0005 — and skip re-fetching
discussions for MRs where neither moved. Every landed `FetchResultMsg` is persisted via
`SnapshotStore.Save`. Manual
refresh (`r`) and the `refresh_interval` timer both repeat the same cycle; a tick is skipped while
a fetch is already in flight.

Each landed fetch also drives, in order: ticket enrichment and the JIRA description back-link via
`ticketsvc.TicketEnricher`/`TicketLinker` (`docs/adr/0003-jira-remote-links.md`), then
`mrsvc.AutoAssignReviewers` for newly opened, ticket-linked MRs with no reviewers yet, gated by
`auto_assign_reviewers.enabled` (`docs/adr/0009-auto-assign-reviewers.md`). `mrboard auto` runs
the same auto-assign step as a standalone command, outside the TUI.

### Review size stage

`FetchAll` ends with an always-on **size stage** (`gitlabadpt/diffstats.go`), running concurrently
with phase-2 discussions; the result is one fetch and one snapshot save. The thin phase-1 query
carries each MR's diff head SHA. Only MRs whose SHA moved get per-file `diffStats`, in aliased
GraphQL batches (`gqlDiffStatsBatchSize`, 30); a failed batch leaves its MRs with an unknown size
and joins `FetchAll`'s partial-result errors. The snapshot stores per-file stats, not the computed
size: `domain.SizeExclusions.MeasureReviewSize` derives it at read time from the built-in globs,
`review_size.exclude` and the `.gitattributes` rules riding on each MR. `.gitattributes` is read
per (project, target branch), or at the head SHA for an MR that changes it, in one aliased `repository.blobs` query and cached on disk for 24h
beside the ticket cache. See `docs/adr/0015-review-load-view.md` ("Fetch placement and caching").

### Review load: merged listing, `mrboard load`, load view

`mrsvc.FetchOptions.MergedSince` (zero = skip) adds a merged-after listing over the board's
sources to the list stage, through the same dedup and exclusions. Merged MRs take the thin query
and the size stage but skip phase-2 discussions, and persist in a separate
`domain.MergedSnapshotStore` (`snapshotstore`, tagged with the sprint start, dropped when it
changes). The board passes zero, so a board-only fetch is unchanged and merged MRs never join the
board's MR set or its snapshot.

`mrsvc.ComputeLoad` (`mrsvc/load.go`) is the pure computation shared by the CLI and the TUI: it
takes the fetched MRs plus the active sprint's start and issue keys (from `ticketsvc`), the team
roster, the header filters and the size exclusions/thresholds, and returns a `mrsvc.Load` of
groups (per person or per ticket), lines and totals.

```mermaid
graph TD
    S["ticketsvc: active sprint<br>start date + issue keys"] --> F
    F["MergeRequestSource.FetchAll<br>MergedSince = sprint start"] --> M["open MRs + merged MRs<br>(merged snapshot) with review size"]
    M --> L["mrsvc.ComputeLoad<br>population, crediting, totals, sort"]
    S --> L
    L --> C["mrboard load<br>tree or --json"]
    L --> T["TUI load view (L)<br>loadViewWidget"]
    C --> R["tui.RenderLoad<br>plain function, no Bubble Tea model"]
    T --> R
```

`mrboard load` (`internal/cmd/mrboard/load.go`) calls the same core fetch as `mrboard fetch`
(snapshot cache, saved reviewer-MRs and assigned-MRs settings) with `MergedSince` set to the sprint start, then
`ComputeLoad` and `tui.RenderLoad`, or serialises the rows with `--json`. It errors when no sprint
can be scoped. Its `--group`, `--sort` and `--remaining` flags are never persisted. `mrboard fetch
--merged-since` drives the same merged listing without the ticket port. The keys `fetch` prints are
listed in [fetch-json.md](fetch-json.md).

In the TUI, `L` opens the load view (`internal/tui/load_view.go`, `load_mode.go`), a full-screen
widget over the same rows and renderer. Opening it renders the cached merged snapshot and starts a
fetch with `MergedSince`; refreshes keep passing it until the view closes. Group, sort and
remaining-only persist in `state.yaml` (`load_group`, `load_sort`, `load_remaining`); the CLI
ignores them.

Detail panel (`↵`) calls `MergeRequestSource.GetDetail(ctx, projectID, mrIID)`.

Diff view (`d`) calls `MergeRequestSource.GetDiff(ctx, projectID, mrIID)`, then lazily calls
`MergeRequestSource.GetFileContent(ctx, projectID, path, ref)` per file on demand.

Approver editor (`a`) calls `GetProjectMembers` / `SaveApprovers` and re-fetches the affected
MR via `FetchMR` after a successful write.

The Notify keybinding (`n`) calls `domain.Notifier.Notify(ctx, mr)`, implemented by `teamsnotify`
for Microsoft Teams.

With `notifications.teams.announce_approver_changes`, every fetch also hands each MR whose
required-approver set changed to `mrsvc.AnnounceApproverChange`, and so does the approver editor's
save: `mrsvc.ApproverClaims` (implemented by `gitlabadpt` as a ledger of internal MR notes, folded by
`domain.FoldApproverClaims`) elects one instance and returns the set the change replaces and, as the
ledger records it, whether mrboard's editor wrote the new set. The winner
builds a `domain.ApproverChange` (who gained and who lost required-approver status, and whether
mrboard's editor or something else changed the rule) and calls `domain.Notifier.NotifyApproverChange`.
See `docs/adr/0014-approver-change-announcements.md`.

`internal/tui/version.go`'s `versionWidget` owns the update check end to end: a forced check on
launch, a recurring one every `update_check.cache_ttl`, the footer badge and its `u` hint, the
enablement of the `u` binding, and the `tea.ExecProcess` run on confirm. All of it is skipped for
a "dev" build (`docs/adr/0010-self-update-check.md`). `mrboard --update` is the non-interactive
form: same port, same `internal/selfupdate` command, no TUI.

## File layout

```
mrboard/
  cmd/mrboard/
    main.go                # Signal handling; calls mrboardcmd.Execute
  internal/
    cmd/mrboard/
      root.go              # Cobra root command wrapped by fang; boots core, launches the board by default
      board.go             # execBoard — launches the TUI
      fetch.go             # `mrboard fetch` — one-shot JSON dump, mirrors the TUI's read path
      load.go              # `mrboard load` — review load report for the active sprint (adr/0015)
      auto.go              # `mrboard auto` — one-shot auto-assign-reviewers write (adr/0009)
      update.go            # `mrboard --update` — check and install a newer release (adr/0010)
      version.go           # `mrboard version` subcommand
    config/
      config.go            # AppConfig, Load(), typed sub-config accessors
      demo.go              # DemoConfig() — in-memory config for --demo, no file/network needed
    core/
      core.go              # Composition root — builds and wires all dependencies
      demo.go              # NewDemo() — wires Core against demoadpt instead of real adapters
    selfupdate/
      selfupdate.go        # The fixed brew command that upgrades this binary (adr/0010)
    domain/
      mr.go                # All domain types (see domain-model.md)
      reviewsize.go        # ReviewSize, SizeExclusions, size buckets (see domain-model.md)
      gitattributes.go     # .gitattributes generated-file rules
      state.go             # StateStore + SnapshotStore interfaces
      service/mrsvc/
        mrsvc.go           # MergeRequestSource port + SourceType, Source, Config
        filter.go          # MR filtering helpers
        load.go            # ComputeLoad — review load population, crediting, totals (adr/0015)
        auto_assign.go     # AutoAssignReviewers eligibility + write (adr/0009)
        reviewer_writes.go # ApplyReviewerChanges — shared reviewer/approver write path
        mocks/             # mockery-generated doubles
      service/ticketsvc/
        ticketsvc.go       # Vendor-neutral TicketEnricher/TicketLinker ports
        mocks/             # mockery-generated doubles
      service/updatesvc/
        updatesvc.go       # Vendor-neutral UpdateChecker port (adr/0010)
        mocks/             # mockery-generated doubles
    adapters/
      gitlabadpt/
        gitlabadpt.go      # MergeRequestSource implementation (REST + GQL)
        mapper.go          # Maps pkg/gitlab types → domain.MergeRequest
        dedup.go           # Cross-source deduplication
        diffstats.go       # SHA-keyed review-size stage (batched diffStats)
        gitattributes.go   # per-project .gitattributes read, 24h disk cache
      jiraadpt/
        jiraadpt.go        # ticketsvc.TicketEnricher + TicketLinker via pkg/jira, disk-cached
      teamsnotify/
        teamsnotify.go     # domain.Notifier for Microsoft Teams via a Power Automate webhook
      githubadpt/
        githubadpt.go      # updatesvc.UpdateChecker via pkg/github, semver-compared, disk-cached (adr/0010)
      statestore/
        statestore.go      # domain.StateStore on local disk (XDG data dir)
      snapshotstore/
        snapshotstore.go   # domain.SnapshotStore — versioned JSON cache (XDG cache dir)
      demoadpt/
        demoadpt.go        # every driven port, backed by an in-memory dataset (--demo)
        fixture/*.yaml     # the embedded demo datasets (gif, reviewers, auto-assign); see adr/0006-demo-mode.md
    log/
      log.go               # slog wrapper (file + stderr)
    tui/
      keys.go              # Concrete KeyMap structs + per-context bindings — keybindings live here only
      keymap.go            # Action/Context/Category primitives + Act() — generic keybinding infra
      styles.go            # Styles struct — all lipgloss styles live here only
      model.go             # Root tea.Model — program state, message routing
      dirtyset.go          # dirtySet — guards in-flight local edits against a stale fetch overwrite
      board.go             # Board widget — column layout, cross-column focus
      column.go            # Column widget — one per MRPhase
      card.go              # MR card widget — one per domain.MergeRequest
      load_view.go         # Review load view widget (press L)
      load_mode.go         # Load mode wiring: open/close, merged fetch, header
      loadtree.go          # RenderLoad — the load tree renderer shared with `mrboard load`
      detail.go            # Detail panel widget — description + discussion threads
      diff_view.go         # Full-screen diff view widget (press d)
      approver_editor.go   # Approver editor overlay (press a)
      batch_preview.go     # Preview overlay for a batch reviewer edit
      settings_widget.go   # Settings overlay (press ,) — Filters/Sorting/Theme tabs
      overlay_router.go    # overlayKind — which exclusive overlay owns input focus
      help_modal.go        # Full keybinding help modal (press ?)
      version.go           # Version footer segment + update check/badge/run (adr/0010)
      confirm.go           # Reusable yes/no dialog overlay
      command_argv.go      # Resolves external-command argv templates against MR metadata (adr/0004)
      jira_icons.go        # Issue-type icon lookup for JIRA-linked MR titles
      footer.go            # Help/keybinding bar
      header.go            # Header bar (filter bar + title + board chrome)
      spinner.go           # Loading overlay
      state.go             # Shared TUI state types
      viewport.go          # Viewport helper
      theme.go             # Theme application to Styles
      themes.go            # Built-in theme definitions
  pkg/
    gitlab/
      client.go            # Authenticated REST + GQL client
      graphql.go           # GraphQL query helpers
      config.go            # pkg/gitlab.Config
    jira/                  # JIRA REST client, used by internal/adapters/jiraadpt
    github/                # Unauthenticated GitHub releases-API client, used by githubadpt
    theme/
      model.go             # Theme model
      theme.go             # Token → color resolution
  docs/
    architecture.md        # This file
    domain-model.md
    tui-conventions.md
    configuration.md
    theme-format.md
    keybindings.md
    clean_architecture.md
    adr/                   # Architecture Decision Records
    agents/                # Pointer docs for agent workflow (issue tracker, triage labels, domain docs)
  mrboard.yaml.example
  AGENTS.md                # Symlinked as CLAUDE.md
```

## Dependencies

| Package | Purpose |
|---|---|
| `charm.land/bubbletea/v2` | TUI event loop (Elm architecture) |
| `charm.land/lipgloss/v2` | Terminal styling |
| `charm.land/bubbles/v2` | Pre-built widgets (spinner, key bindings, help, viewport) |
| `github.com/spf13/viper` | YAML config loading + env-variable binding |
| `github.com/go-ozzo/ozzo-validation/v4` | Declarative config validation |
| `github.com/spf13/cobra` | CLI command structure |

## Config

Loaded from `~/.config/mrboard/mrboard.yaml` (XDG default), `./mrboard.yaml`, or a path given
with `--config`/`-c`. `$GITLAB_TOKEN` overrides `gitlab.token` and `$JIRA_TOKEN` overrides
`jira.api_token`, both from the config file.

```yaml
gitlab:
  url: https://gitlab.example.com
  token: glpat-xxx          # or set $GITLAB_TOKEN; needs api scope for write operations
  timeout: 30s              # default: 30s

sources:
  - type: group
    ids: [my-team]

  - type: user
    ids: [alice, bob]

excluded_authors:
  - renovate-bot

current_user: alice

log:
  path: /tmp/mrboard.log    # optional; omit to disable
  level: info               # debug | info | warn | error
```
