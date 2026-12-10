# TUI Conventions

The TUI lives entirely in `internal/tui/`. Only this package may import charmbracelet libraries,
with one exception: `internal/cmd/mrboard` imports `charm.land/fang/v2` to style cobra's help,
version and error output. Fang wraps command execution and renders nothing the TUI owns, so it
does not put a second renderer in the CLI layer — anything beyond that (lipgloss, bubbles, a
bubbletea program) still belongs in `internal/tui`.

## Ecosystem versions — import paths

We target the **v2** ecosystem. Do not use v1 import paths. Mixing v1 and v2 is a compile error.

| Library | v1 (do NOT use) | v2 (use this) |
|---|---|---|
| Bubble Tea | `github.com/charmbracelet/bubbletea` | `charm.land/bubbletea/v2` |
| Lip Gloss | `github.com/charmbracelet/lipgloss` | `charm.land/lipgloss/v2` |
| Bubbles | `github.com/charmbracelet/bubbles` | `charm.land/bubbles/v2` ⚠️ |

⚠️ Bubbles v2 import path: the upgrade guide confirms bubbletea and lipgloss moved to `charm.land`.
Bubbles is expected to follow. **Verify against `go.mod` when first running `go get`** — if
`charm.land/bubbles/v2` resolves, use it; otherwise fall back to `github.com/charmbracelet/bubbles/v2`.

## v2 breaking changes you must know

These are hard API differences from v1. Do not write v1-style code.

**`View()` returns `tea.View`, not `string`:**
```go
// WRONG (v1)
func (m model) View() string { return "..." }

// CORRECT (v2)
func (m model) View() tea.View { return tea.NewView("...") }
```

**AltScreen and mouse are set in `View()`, not `NewProgram()`:**
```go
// WRONG (v1)
tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())

// CORRECT (v2) — root model's View() only
func (m rootModel) View() tea.View {
    v := tea.NewView(m.renderBoard())
    v.AltScreen = true
    return v
}
// NewProgram takes no options:
tea.NewProgram(model{})
```

**Key events use `tea.KeyPressMsg`, not `tea.KeyMsg`:**
```go
// WRONG (v1)
case tea.KeyMsg:
    switch msg.String() { ... }

// CORRECT (v2)
case tea.KeyPressMsg:
    switch msg.String() { ... }
```

**`key.Matches` works the same in v2** — the `bubbles/key` API is unchanged.

## Bubbles widget inventory

Use widgets from the bubbles library before building your own. Reference:

| Widget | Package | Use in mrboard |
|---|---|---|
| `spinner.Model` | `bubbles/spinner` | ✅ Loading overlay in `spinner.go` |
| `key.Binding` | `bubbles/key` | ✅ Wrapped by `Action` in `keymap.go`; all definitions in `keys.go` |
| `help.Model` | `bubbles/help` | ❌ Replaced by the priority footer + `?` help modal (see [keybindings.md](keybindings.md)) |
| `viewport.Model` | `bubbles/viewport` | ✅ Column scroll if card count exceeds height |
| `list.Model` | `bubbles/list` | ❌ Too opinionated — build own card list |
| `table.Model` | `bubbles/table` | ❌ Not a kanban layout |
| `textinput.Model` | `bubbles/textinput` | ❌ No text input needed |
| `progress.Model` | `bubbles/progress` | ❌ Not needed |
| `paginator.Model` | `bubbles/paginator` | ❌ Not needed |

**Do not reimplement spinner or key matching.** These are provided by bubbles. Help rendering
is mrboard's own system — see [keybindings.md](keybindings.md).

Bubbles ships no yes/no dialog (only `huh`, a full form framework, does), so `confirm.go` is
mrboard's own. Reuse it for any confirmation rather than writing a second one.

### Spinner usage pattern

```go
import "charm.land/bubbles/v2/spinner" // adjust path after go.mod resolution

type loadingModel struct {
    spinner spinner.Model
}

func newLoadingModel() loadingModel {
    s := spinner.New()
    s.Spinner = spinner.Dot
    return loadingModel{spinner: s}
}

func (m loadingModel) Init() tea.Cmd     { return m.spinner.Tick }
func (m loadingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    var cmd tea.Cmd
    m.spinner, cmd = m.spinner.Update(msg)
    return m, cmd
}
func (m loadingModel) View() tea.View    { return tea.NewView(m.spinner.View()) }
```

### Help/footer pattern

The footer and the `?` help modal are driven by the keybinding context stack — the full
design lives in [keybindings.md](keybindings.md). In short: every action is defined once in
`keys.go` as an `Action` (binding + priority + category) inside a `Context`; the root model
derives the active context stack from its state (`baseStack()`), and `footer.go` /
`help_modal.go` render from that stack. Never render bindings any other way.

## File responsibilities

| File | Owns |
|---|---|
| `keymap.go` | Keybinding machinery — `Action`, `Context`, `NewContext` (conflict panic), footer/help section builders |
| `keys.go` | All keybinding definitions — the only file where `Act()` may be called |
| `help_modal.go` | `?` help modal — centered contextual card built from the context stack; its Keys tab is a read-only grid of columns paged with `↑`/`↓` |
| `styles.go` | All lipgloss styles — one `Styles` struct, nowhere else |
| `model.go` | Root `tea.Model` — program state, child composition, message routing |
| `dirtyset.go` | `dirtySet` — write-race guard for local writes racing a landing fetch (docs/adr/0005) |
| `board.go` | Board widget — column layout, cross-column focus |
| `column.go` | Column widget — one per `MRPhase`, owns its card list |
| `card.go` | Card widget — renders one `domain.MergeRequest` |
| `detail.go` | Detail panel widget — MR description + discussion threads |
| `loadtree.go` | Review load tree renderer (`RenderLoad`) — shared by `mrboard load` and the load view, line by line (docs/adr/0015) |
| `load_view.go` | Load view widget (`L`) — the load tree with a selection over MR lines; owns group/sort/remaining-only and computes the load |
| `load_mode.go` | Root model side of the load view — open/close, the merged listing a fetch adds while it is open, the merged snapshot, the load's inputs |
| `diff_view.go` | Full-screen diff view (`d`) — per-file lazy fetch + difft/go-gitdiff rendering |
| `command_argv.go` | External command launcher — resolves a configured command's argv template against an MR (docs/adr/0004-external-command-launcher.md); exec + suspend/resume dispatch itself lives in `model.go` (`execCommandCmd`) |
| `approver_editor.go` | Reviewer/approver editor overlay (`a`) — reads every approval rule, writes only the `approvers_mrboard` rule and never changes another one: required approvers other rules contribute (ADR-0016) show ticked and locked with the rule name (`🔒 <rule>`), and non-reviewer ones on a `🔒 also approvers:` line; also shows a sibling-MR panel (tab) when the MR shares a JIRA key with other open MRs, previewing what applying the edit would add to each. Fixed-height body in every mode |
| `batch_preview.go` | Per-MR preview screen shown before writing to sibling MRs — siblings start unchecked (opt-in, `ctrl+a` ticks all / none), each row shows its additions-only diff, fixed layout (docs/adr/0008-reviewer-write-use-case.md) |
| `version.go` | Version widget — footer version segment, release check cadence, update badge + `u` hint, and the self-update run (docs/adr/0010-self-update-check.md) |
| `confirm.go` | Reusable two-button yes/no dialog — parameterized by title, optional body, accept verb, and the message to emit on yes |
| `settings_widget.go` | Settings overlay (`,`) — Filters/Sorting/Theme tabs |
| `overlay_router.go` | `overlayKind` — which exclusive overlay owns key input and rendering focus |
| `jira_icons.go` | Issue-type icon lookup for JIRA-linked MR titles |
| `footer.go` | Footer bar — priority-filled keybinding hints, with `version.go`'s segment pinned right |
| `header.go` | Header bar — filter bar, title, and board chrome, each in its own zone (docs/adr/0012-header-filter-state.md) |
| `sprint_left.go` | `sprintTimeLeft` — pure "3d left" / "5h left" / "ends today" / "ended" wording for the header's sprint segment |
| `spinner.go` | Loading overlay |
| `state.go` | Shared TUI state types |
| `viewport.go` | Viewport helper |
| `theme.go` | Maps a `pkg/theme.Theme` to a `Styles` instance |
| `themes.go` | Built-in theme definitions |

## Widget contract

Every widget must be a struct implementing:

```go
func (w *Widget) Init() tea.Cmd
func (w *Widget) Update(msg tea.Msg) (tea.Model, tea.Cmd)
func (w *Widget) View() tea.View
```

Only the **root model's** `View()` sets `AltScreen = true`. Child widgets return plain
`tea.NewView(content)` — the root composes them with Lip Gloss and wraps the final string.

Widgets carry their own `focused bool`. When `focused == false`, render with muted styles.
Parent models call `widget.SetFocused(bool)` before delegating `Update`.

Root `model.go` is the only place that handles `tea.WindowSizeMsg` and propagates dimensions
down to children. Widgets never call `tea.WindowSize()` themselves.

A widget owns its own state, async cadence, and keybinding enablement; `model.go` routes messages
to it and composes its output, and holds no copy of what the widget owns. The two resources a
widget cannot own — the overlay router and the toast queue, both screen-wide — are reached by
emitting `dismissOverlayMsg` and `toastMsg`, which the root serves in `handleWidgetMsg`.

## Keybindings — keys.go

Full design: [keybindings.md](keybindings.md). The rules that matter day-to-day:

- Every action is defined **exactly once** in `keys.go` via `Act(helpKey, label, priority,
  category, keys...)`, inside a per-context keymap struct registered with `NewContext`.
  `TestBindingsDefinedOnlyInKeys` fails the build if `Act`/`key.NewBinding` appears elsewhere.
- No raw string key checks (`msg.String() == "r"`). Dispatch with `action.Match(msg)`.
- Labels are static verbs ("sort", not "sort:repo·id↑") — state indicators belong in the header.
- A duplicate key **within** a context panics at init and fails `TestNoKeyConflicts`.
  Reusing a key across contexts is legal shadowing (top of stack wins).
- New overlay = new context: add a keymap struct + `NewContext` in `keys.go`, return it from
  `baseStack()` in `model.go`. Footer and `?` modal update automatically.
- Contexts owning a focused text input are marked `WithCapturesText()` so printable keys
  (including `?` and `q`) reach the input.

Example (board):

```go
type BoardKeyMap struct {
    Up, Down, Left, Right Action
    Detail, Refresh, Open Action
    // …
}

var DefaultBoardKeyMap = BoardKeyMap{
    Up:      Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
    Refresh: Act("r", "refresh", PriorityCommon, CategoryAct),
    // …
}

var BoardCtx = NewContext("board", "Board", &DefaultBoardKeyMap,
    WithFooterGroup("↑↓←→", "move", &DefaultBoardKeyMap.Up /* … */),
)
```

## Styles — styles.go

`Styles` is instantiated once by `NewStyles(theme)` and passed into every widget at
construction time. All fields use `charm.land/lipgloss/v2`. No inline `lipgloss.NewStyle()`
calls are permitted outside `styles.go`.

The struct is the source of truth — see `styles.go` for the full field list. Representative
groups:

```go
type Styles struct {
    // Column
    ColumnHeader, ColumnBorder, ColumnBorderFocused, ColumnBorderFocusedInactive lip.Style

    // Card
    Card, CardFocused, CardFocusedInactive lip.Style
    CardTitle, CardTitleMergeable          lip.Style  // CardTitleMergeable = title when MR is in Approved column and GitLab says mergeable
    CardMeta, CardAuthor                  lip.Style
    CardFocusedBg                         lip.Style  // background fill behind every cell of the selected card

    // Reviewer pills
    PillNotStarted, PillCommented, PillReReview, PillApproved lip.Style
    PillBracket                                               lip.Style
    ReviewerName, ApproverName                                lip.Style  // ApproverName uses ColorApprover token

    // Detail panel
    DetailPanel, DetailTitle, DetailMeta, DetailBody, DetailSectionHeader lip.Style

    // Popup (filter / theme picker / approver editor)
    PopupBorder, PopupTitle, PopupDivider, PopupHint lip.Style
    PopupItem, PopupItemFocused                      lip.Style
    PopupItemMarkerOn, PopupItemMarkerOff            lip.Style
    PopupSection, PopupSectionFocused                lip.Style

    // Status / duration
    DurationUrgent, DurationWarning, DurationOk lip.Style

    // Header
    Header, HeaderTitle, HeaderStats                  lip.Style
    HeaderFilterBar, HeaderFilterSep                  lip.Style
    HeaderFilterScope, HeaderFilterReduce             lip.Style
    HeaderCountShown, HeaderCountTotal                lip.Style

    // Misc
    Footer, FooterVersion lip.Style
    EmptyColumn           lip.Style
    ErrorMsg              lip.Style
    ScrollIndicator       lip.Style
    MRNumberBang          lip.Style
}
```

## Message types

Custom messages are defined in `model.go`:

```go
type FetchResultMsg struct {
    MRs    []domain.MergeRequest
    Errors []error
}

type FetchErrMsg struct{ Err error }
```

The refresh `tea.Cmd` returns one of these. Widgets receive them via the normal `Update` dispatch.

## Layout

```
┌─────────────────────────────────────────────────────────────┐
│  Draft (0)   │  Needs Review (2)  │  Needs Author (1)  │  Approved (1)  │
│              │  ┌──────────────┐  │  ┌──────────────┐  │  ┌───────┐  │
│  (empty)     │  │ MR title...  │  │  │ MR title...  │  │  │ ...   │  │
│              │  │ @author  2d  │  │  │ @author  4h  │  │  └───────┘  │
│              │  │ [alice ⏳ 1d]│  │  │ [bob 💬 3h]  │  │             │
│              │  └──────────────┘  │  └──────────────┘  │             │
│              │  ┌──────────────┐  │                     │             │
│              │  │ ...          │  │                     │             │
│              │  └──────────────┘  │                     │             │
├─────────────────────────────────────────────────────────────────────────┤
│  ↑/↓ navigate  ←/→ switch column  r refresh  o open  q quit           │
└─────────────────────────────────────────────────────────────────────────┘
```

Reviewer pill icons: `⏳` not_started · `💬` commented · `🔄` re_review_requested · `✓` approved

`⏳` and its waiting duration are shown only for reviewers with `IsApprover == true` — basic
reviewers are not held to a review SLA in mrboard's domain model. A not-started basic reviewer
renders with no icon at all (`[bob]`, not `[bob ⏳ ...]`); a re-review-requested basic reviewer
keeps the `🔄` icon but shows no duration. `💬` and `✓` (and their durations) are unaffected by
`IsApprover` since they reflect real reviewer activity, not an SLA. See `reviewerIcon` and
`showWaitingDuration` in `card.go`.

## Async operations — mandatory spinner feedback

**Every async operation that touches the network or runs an external process MUST show a
spinner in the relevant part of the UI while in-flight.** Never leave the user staring at
blank space or stale content while work is happening.

Patterns:
- **Full-screen loading** (e.g. initial board fetch): show the global spinner overlay
  (`spinnerWidget`) over the full body.
- **Panel loading** (e.g. detail fetch, diff view initial load): replace the panel body
  with a centered spinner string (e.g. `d.styles.DetailMeta.Render("⠋ Loading…")`).
- **Per-item loading** (e.g. per-file diff render in the diff view): render a spinner
  placeholder in the item's slot while the async cmd is in-flight.

Never render a blank panel, empty list, or silent cursor while an async cmd is running.
The spinner gives the user confidence the app is working and prevents spurious key presses.

**Exception — external command launcher.** A configured command (`commands:` in
`mrboard.yaml`, see [keybindings.md](keybindings.md#configured-commands-external-launcher))
suspends the whole TUI via `execForeground` (`tea.Exec` over a PTY that keeps the alt screen, ADR-0004 "Terminal handoff") instead of showing a spinner: the
child process takes over the terminal entirely until it exits, at which point
mrboard redraws. There is nothing to spin — the terminal isn't mrboard's to
render into for the duration of the call.

When a foreground command returns (any exit code), mrboard refetches only that MR in the
background, with no spinner either, and replaces its card in place; a failed refetch is toasted
and the old card stays (ADR-0004 "Refresh on return"). Detached commands refresh nothing.

## UX rules

- Focus starts on the first non-empty column's first card at startup
- `↑`/`↓` stops at the first and last card of a column — it never wraps, so the position in the
  column's sort order stays readable
- `←`/`→` moves to the nearest card in the adjacent column (same row index, clamped)
- Refresh (`r`) shows the spinner overlay; board is not interactive while loading
- If the focused card is removed after a refresh, focus moves to the card above it (or the column header if empty)
- Error messages are shown inline below the board, not as a modal
- **The selected card is the only card with a thick frame.** `CardFocused` draws a thick border in
  the accent colour and fills the whole card with `CardFocusedBg` (`fillBackground` in `card.go`
  re-opens the fill after each styled span's reset). While another widget has the keyboard (the
  detail panel), `CardFocusedInactive` keeps the thick frame in a muted colour without the fill, so
  the selection stays visible. No other state changes a card's border: shape, fill and colour are
  reserved for the selection, so it never has to be told apart by hue alone
- **Never move what the user is looking at because of their own input.** This holds for every
  overlay, dialog, tab bar and panel, not only the ones named below. Toggling a checkbox,
  switching a tab or a panel, removing a row, typing a filter or scrolling changes the content of
  the widget, not its size or the position of anything else, and above all not the position of the
  part the eye rests on while the user acts: the tab headers of a tabbed card, the title of a
  dialog, the focused row. A widget with several views (tabs, modes) is as tall and as wide as its
  largest view, capped to the terminal and to a fixed maximum so it stays a card over the board,
  and every view is padded to that size. Concretely, in the reviewer editor and the batch preview,
  and in the help card (`help_modal.go`: `bodyRows`, `bodyWidth`, `padBody`), which takes its size
  from the terminal alone (half its height and half its width, widened to the widest Legend line)
  so no tab and no filter can change it:
  every mode renders to the same number of lines (pad the body, don't let it shrink); a row that
  can show extra information (a diff) always shows it and only restyles it when its state changes;
  variable text goes in a fixed-width slot (truncate and pad) and every line is padded to the
  widest one any row can produce, measured over all rows and not only the visible window; anything
  that appears for the focused row gets its height reserved for the tallest case. New overlays
  should assert this in a test by comparing `layoutShape(render())` before and after the input.
