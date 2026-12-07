# Keybinding & Help System

Design for mrboard's keybinding registry, contextual footer, popup hint lines and `?`
help modal. Replaces the legacy per-widget `KeyMap` structs and manual
`footer.SetKeyMap` swaps.

**The list of keys is not written here.** [keybindings-reference.md](keybindings-reference.md)
is generated from the registry, one table per context, and a test fails when it is stale
(see [Generated reference](#generated-reference)). This page holds the design only, so it
cannot drift from the keymap.

## Goals

1. **Single source of truth** — an action and its key binding are defined in exactly
   one place. Widgets, footer, popup hint lines, help modal and the generated reference
   all consume that one definition.
2. **Minimal, prioritized status line** — the footer never overflows: it shows
   `? help` plus as many bindings as fit (by priority), and the version is always
   visible, pinned to the right edge.
3. **Full contextual help on demand** — `?` toggles a centered modal listing every
   binding reachable *right now*, grouped by category.
4. **Self-consistent** — duplicate keys within a context are detected at init
   (panic) and in tests (`just check` fails).
5. **Composable contexts** — what is active is a *stack* of contexts (base →
   board → detail → overlay), computed from model state, never synced imperatively.
6. **Documented from the code** — the keybinding reference is generated from the
   registry, never typed.

## Concepts

### Action

An `Action` wraps a `bubbles/key.Binding` with display metadata:

```go
type Action struct {
    key.Binding          // keys + help text (verb label, e.g. "sort" — never state)
    Priority Priority    // footer eligibility: P0 always, P1 core, P2 common, P3 modal-only
    Category Category    // help-modal grouping: Navigate, Act, View, General
}
```

- **Labels are static verbs.** State that used to be smuggled into labels
  (`sort:repo·id↑`, `my view`/`team view`) is rendered as a header indicator
  instead — it is state, not help.
- `Priority` decides footer inclusion order; `Category` decides modal grouping.
- `Act(helpKey, label, priority, category, keys...)` builds one. `helpKey` is the display
  form (`↑/k`); `keys` are the raw Bubble Tea key names it matches.

### Context

A context is a typed struct whose fields are `Action`s, plus metadata:

```go
type BoardKeyMap struct {
    Up, Down, Left, Right Action
    Detail, Refresh, Sort ... Action
}

var BoardCtx = NewContext("board", "Board", &DefaultBoardKeyMap)
```

`NewContext` uses reflection **once at init** to enumerate `Action` fields in
declaration order. That enumeration drives everything downstream (footer order
within a priority tier, modal rows, conflict check, the generated reference) — adding a
field to the struct is the *only* step needed to register a new binding. Every context
built this way is added to the registry (`AllContexts()`).

A context carries options that say how it takes part in the stack:

| Option | Meaning |
|---|---|
| `WithCapturesText()` | A focused text input owns printable keys, `?` and `q` included. Base-context actions are suppressed while it is on top, and the footer shows only the context's own keys. |
| `WithModal()` | A dialog that answers to its own keys only. Base-context actions are suppressed while it is on top, and the footer shows only the dialog's own keys. |
| `WithFooterTransparent()` | Adds bindings that shadow lower contexts without owning the status line: the footer renders the nearest context below it that does. |
| `WithFooterGroup(key, label, members...)` | Collapses several actions into one footer item (e.g. four arrows into `↑↓←→ move`). The help modal still lists each member. |
| `WithRoot()` | A root screen (the base, the board): nothing sits below it, so it need not bind `esc`. |
| `WithOpenedBy(&action)` | Links the context to the action that opens it, so a test can check the panel closes on that key. Does not change dispatch. |

### Context stack (derived, not pushed)

The active stack is computed by pure functions on the model — there is no imperative
push/pop and therefore no way for the footer to drift out of sync (the legacy design had
8 scattered `SetKeyMap` call sites; forgetting one was a recurring bug class). Two layers:

- `baseStack()` is what the screen underneath is showing: `BaseCtx`, then at most one of
  the diff view, settings, the reviewer editor (whichever mode it is in), the batch preview,
  a confirmation dialog, the detail panel, the review load view, or the board.
- `contextStack()` adds what sits above that: `HelpCtx` while the help modal is open and
  `ConfirmCtx` while the quit confirmation is open.

The top context wins on key shadowing and owns the footer and the help content. Widgets
with internal modes expose `Context()`, returning the context matching their current
mode. The reviewer editor has three: the reviewer list, its sibling panel and its search
field.

**Shadowing rule:** a key bound in a higher context wins over the same key
lower in the stack (the diff view's `d` closes it, though the board's `d` opens it). This
is legal and intentional. *Within* one context a duplicate key is always a bug.

### Dispatch

Widgets keep their existing `key.Matches` switches — but they match against the
`Action`s of the shared context definitions, never against locally re-declared
bindings. `key.NewBinding` and `Act` may only be called inside `keys.go` (plus the
constructor itself in `keymap.go`); `TestBindingsDefinedOnlyInKeys` enforces it over the
package.

Actions several contexts share (open MR, diff, copy URL, the author and Jira ID filters)
are declared once in `keys.go` and assigned into each keymap, so their keys cannot drift
between screens.

### Quit and confirmation

`q` only ever quits mrboard, and only after a "Quit mrboard?" confirmation. It is never a
close or back key: panels close with their own key or `esc`. `ctrl+c` quits at once from
anywhere, under the help modal and the confirmation included.

The confirmation is the shared yes/no dialog (`ConfirmCtx`, built with `WithModal()`):
two buttons, the verb and Cancel, opening on the verb. `←`, `→` and `tab` move the focus,
`↵` presses the focused button, and `y`, `n` and `esc` answer directly. It answers to
those keys alone, so `q` and `?` do nothing while it is open. The model reads the quit
dialog's answer itself and shows the dialog above whatever else is open, leaving the
overlay underneath untouched.

### Actions menu

`space` opens the actions menu (`ActionsMenuCtx`, `actions_menu.go`) on the board, in
details and in Review Load, when an MR is selected. Its rows are not listed anywhere:
an `Action` built with `.InMenu(group)` (`MenuOpen`, `MenuReview`, `MenuFilter`;
configured commands get `MenuCommands`) is a row, and `menuRows(stack)` collects them from
the stack the menu was opened from, applying the same shadowing rule as the help modal.
Unavailable actions stay in, dimmed with their reason.

A row runs by its direct key or by `↵` on the highlighted row. Either emits `runActionMsg`
with the action's raw key; the root model closes the menu and dispatches that key to the
layer below through `handleKey`, so an action has one implementation and a turned-off one
answers with its reason toast. The same message is how any panel that lists actions runs
one. Row keys must not collide with the menu's own keys (`↑ ↓ ↵ space esc`), which
`TestActionsMenu_RowKeysNeverCollideWithTheMenusOwnKeys` checks. The design and its
rationale are in [ADR-0019](adr/0019-key-grammar-and-actions-menu.md).

### Popup hint lines

A popup's own hint line is rendered from its context, never typed: `renderHints(ctx)`
lists every enabled action of the context as `key label`, in declaration order, joined
with the footer's separator. Unlike the footer it keeps modal-only actions, because a
popup should list every key it answers to. Settings, the batch preview and the reviewer
editor (all three of its modes) draw their hint lines this way, so rebinding a key
changes the hint with it.

### Configured commands (external launcher)

User-defined commands from `mrboard.yaml`'s `commands:` list (see
`mrboard.yaml.example` and [ADR-0004](adr/0004-external-command-launcher.md))
become a keybinding context at runtime, built by
`BuildCustomCommands(cfg.Commands) *CustomCommands` in `keys.go`.
`CustomCommands.Context()` returns the context; unlike every other context,
its `Action`s are not declared as struct fields — the set of commands is only
known once config is loaded — so it is built via
`NewDynamicContext(name, title string, actions []*Action, opts ...ContextOpt)`
in `keymap.go`, a slice-based sibling to the reflection-based `NewContext`.
Downstream machinery (footer fill, help modal, shadowing) is unchanged, since
none of it depends on how a context's `actions` were populated.
`CustomCommands.Resolve(msg) (config.Command, bool)` is the other half: it
maps a matched `Action` straight back to the `config.Command` it was built
from (recorded at construction time), so dispatch never re-derives that
correspondence from a shared slice index.

The resulting context is pushed only on top of the board — `[Base, Board, Commands]` —
never in Detail, the review load view or an overlay. Sitting above
`Board` means a configured key colliding with a board default (e.g. `r`)
shadows it via the ordinary shadowing rule, with no override logic of its own.
The context is built with `WithFooterTransparent()`: it shadows keys but never
owns the status line, so the footer renders `Board`'s hints (`footerStack` in
`footer.go` drops transparent contexts from the top before choosing).
Every configured command is `PriorityModal` (footer never shows it,
regardless of count) and `CategoryAct` (grouped with the board's other acts in the `?`
help modal).

A duplicate key across two configured commands is rejected by `internal/config`
at load time (mrboard refuses to start) — distinct from `NewContext`'s
init-time panic, which is reserved for bugs in `keys.go` itself, not user
config mistakes.

Because the set is only known at runtime, this context is **not** in the registry and so
not in the generated reference. [configuration.md](configuration.md#external-commands) documents the keys a
user can configure.

### Review load view (`LoadCtx`)

The review load view replaces the board in the stack while it is open
(`docs/adr/0015-review-load-view.md`, "TUI display mode"). Selection moves over MR lines
only. Open, copy URL, diff, refresh, point of view and the author and Jira ID filters
reuse the board's shared `Action` values, so they behave as on the board. Its close key
is the one that opens it, and `esc` also goes back to the board.

## Generated reference

[keybindings-reference.md](keybindings-reference.md) is produced by
`keybindingReference` (`internal/tui/keymap_reference.go`) from `AllContexts()`: one table
per registered context, in registration order, with each action's display key, label and
category. It lists every action, enabled or not, because it documents the keymap rather
than one session's configuration.

| Command | What it does |
|---|---|
| `just keybindings-docs` | Rewrites the reference from the registry. Run it after changing any binding in `keys.go`, and commit the result. |
| `just test` / `just check` | Run `TestKeybindingReferenceIsUpToDate`, which fails with a "run `just keybindings-docs`" message when the committed file differs from the registry. |

Never edit the reference by hand: the next regeneration discards the edit. Do not
re-type key lists in other docs either; link to the reference. Prose that explains a
rule about one key is fine, since the key is not what it documents.

## Footer (status line)

Illustrative shape; the real items come from the top context's priorities. The board
shows the keys that open another screen, `refresh` and `space actions`; the keys that
act on the selected MR are in the actions menu, and the arrows are in help only:

```
 ? help • ↵ details • space actions • tab toggle view • L review load • , settings • r refresh • q quit     v0.7.2
```

Render algorithm, given terminal width `W`:

1. Render the version, pinned right. Reserve its width + 2. **Never dropped.**
2. Start with the `? help` hint (from Base, P0).
3. Walk the top context's actions ordered by `(Priority, declaration order)`,
   then remaining Base actions (`q quit`).
4. Append each `key label` item if it fits *entirely* in the remaining width;
   stop at the first item that doesn't fit (no mid-item truncation).
5. A footer group collapses its members into one item (e.g. the four arrows into
   `↑↓←→ move`).

When the top context owns every key (a text input or a dialog), the footer shows only that
context's own items: the base `? help` and `q quit` are unreachable there, so they are not
advertised. Disabled actions never appear in the footer.

Narrow terminal degradation is therefore automatic and deterministic: `refresh` goes
first, then `settings`, `review load` and `toggle view`, and `details` and
`space actions` outlast them all:

```
 ? help • ↵ details • space actions • q quit                           v0.7.2
```

## Help modal

`?` toggles; `esc` or `?` closes. Rendered as a top layer above whatever is
open (board, detail, or any overlay). Content = the stack's reachable actions, top
context first, grouped by `Category` into aligned columns; keys right-aligned in the
accent color, labels in muted foreground. An action is left out when a higher context
binds one of its keys (shadowing) or when the top context owns every key. Disabled actions
are left out. Sized to content, capped at ~70% of the terminal, centered.

The modal is a self-contained widget (`help_modal.go`) with its own
`Init/Update/View`, styled exclusively from `styles.go` (`Help*` styles).
While open it owns key input (any key other than close is ignored; `ctrl+c` still quits).

## Conflict detection

Two enforcement layers, same predicate:

1. **Init panic** — `NewContext` builds a `key → action` index; a duplicate key
   within the context panics with both action names. Development builds crash
   instantly on a bad edit.
2. **Unit test** — `TestNoKeyConflicts` walks `AllContexts()` (the registry
   populated by `NewContext`) and asserts the same invariant, so `just check`
   catches it even if the TUI is never launched.

Cross-context duplicates are *not* errors (shadowing), but the test emits a
log of shadowed pairs so intentional shadowing stays visible in review.

## Grammar rules

The key grammar of [ADR-0019](adr/0019-key-grammar-and-actions-menu.md) is enforced by
tests that walk `AllContexts()`, so a new panel is checked without anyone remembering to
add it (`internal/tui/keymap_rules_test.go`):

| Rule | How the registry expresses it |
|---|---|
| Every panel has a way back | Every context except a `WithRoot()` one binds `esc`. |
| A panel closes with the key that opened it | A context built `WithOpenedBy(&action)` binds one of that action's keys, unless it captures text. |
| Shift narrows or switches | Every Shift-letter key is `CategoryView`, or sits in `shiftExceptions`, a reviewed list that says why. An entry no key needs any more fails the test. |
| Writes outside mrboard ask first | An action marked `.WritesOutside()` must open a confirm dialog; the test needs a state in `outwardWriterStates` proving it. |

A rule is a function over contexts, so each one is also tested against a context that
breaks it.

### Menu-only actions

An action with no direct key is built with `ActMenuOnly(label, group, category)`. Its raw
key is `menu:<label>`, which no terminal sends, so a stray key press cannot reach it; the
actions menu runs it like any other row, by dispatching that key, so it keeps one
implementation. The menu shows the row with no key, and help shows `menu` in the key
column. Undraft is the one menu-only action.

## Header state indicators

State that a keybinding changes is reported by the header, never by the key's own
label. The header has three zones, each with one job — see
[adr/0012-header-filter-state.md](adr/0012-header-filter-state.md) for why:

```
  6/26 mrs · me · sprint · asg×3          mrboard              just now  sort age↓
  └──────── filter bar ────────┘          └ identity ┘         └── board chrome ──┘
```

| Zone | Owns |
|---|---|
| left | every active filter, and the MR count they produce |
| centre | app or view identity; never carries state |
| right | snapshot age, refresh spinner, sort mode |

The filter bar shows active scopes and exclusion counts. `tab` switches the point of view
and `S` toggles sprint scope. With an MR selected, `I` scopes to its Jira ID and `A` scopes
to its [author](../GLOSSARY.md#merge-requests). The bar shows the selected values as
`OD-123` and `author @username`. Each scope shows the key that clears it, taken from
the keymap: `me (tab)`, `sprint (S)`, `OD-123 (I)`, `author @username (A)`. Pressing the
shortcut again clears the scope.
To switch values, clear the scope, select another MR, then press the shortcut again.
Both shortcuts work on the board, in details, and in Review Load for the current session.

A `tag×n` segment counts values hidden by a list in the Filters tab
(`col`, `asg`, `rev`, `tkt`).

The count leads the bar and is never dropped. With nothing filtered it reads `26 mrs`
on the plain header background; as soon as any filter is on it becomes `6/26 mrs` on a
tinted strip — the slash is what signals that filtering is active at all.

Pieces are dropped whole as the terminal narrows, never truncated, in this order:
title, sort, `tkt`, `rev`, `col`, `asg`, age, `sprint`, point of view, Jira ID, author. Anything dropped from the
bar is counted by a trailing `+n`, and the refresh spinner outlives the age label it
belongs to.

## File layout

| File | Role |
|---|---|
| `internal/tui/keymap.go` | `Action`, `Category`, `Priority`, `Context`, `NewContext` (reflection + conflict panic), `NewDynamicContext` (slice-based, for configured commands), the registry, `renderHints` |
| `internal/tui/keys.go` | **Only** place where `key.NewBinding` and `Act` appear: all context definitions, plus `CustomCommands`/`BuildCustomCommands` |
| `internal/tui/keymap_reference.go` | Renders the registry as the keybinding reference |
| `internal/tui/footer.go` | Priority-fill renderer; version pinned right |
| `internal/tui/help_modal.go` | `?` modal widget |
| `internal/tui/quit_confirm.go` | The "Quit mrboard?" dialog |
| `internal/tui/keymap_test.go` | conflict test + single-definition-site test |
| `internal/tui/keymap_rules_test.go` | grammar rules checked across every registered context |
| `internal/tui/keymap_reference_test.go` | reference renderer tests + the stale-reference check |
| `docs/keybindings-reference.md` | Generated by `just keybindings-docs`; never edited by hand |

## Legacy → new mapping

| Legacy | Replacement |
|---|---|
| `KeyMap` / `DetailKeyMap` / `DiffViewKeyMap` / `SettingsKeyMap` / `ReviewerEditorKeyMap` / `BatchReviewerEditorKeyMap` / `BatchPreviewKeyMap` | Context structs of `Action` fields (same names, `-Ctx` values) |
| `ShortHelp` / `FullHelp` + `bubbles/help.Model` | footer priority-fill + help modal (bubbles/help dropped) |
| `footer.SetKeyMap(...)` ×8 | `m.contextStack()` (derived) |
| `m.keys.Sort = key.NewBinding(...)` rebuilds | header indicator, static label |
| `CloseDetail` in board KeyMap | `Close` in Detail context |
