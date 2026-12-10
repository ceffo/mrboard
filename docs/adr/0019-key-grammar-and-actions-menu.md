# 0019 — Key grammar and the actions menu

**Status**: Accepted. Builds on the quit rule shipped in #135 and the availability model
(`Action.Disable`, the `Unavailable` state) shipped in #140. Amended by PR #167: the help's
Keys tab no longer runs actions (see the amendment at the end).

## Context

mrboard has grown many actions, and a user cannot tell what exists or how to reach it.

- The footer spends its width on keys every terminal user knows, while the actions that
  apply to the selected MR, and every configured custom command, appear only in the `?`
  help.
- Capital letters follow no rule. `S`, `I`, `A` and `R` narrow the board, but `J` and `U`
  act on the selected MR and `L` switches view. Nothing helps a user guess a key.
- A user who cannot remember a letter has no way to see what they can do to the MR in
  front of them.

Two things were missing: a written rule for what a key does, and one place that lists
every action on the selected MR.

## Decision

### The key grammar

One rule decides what a key does, and every keymap context follows it.

- **Lowercase acts.** A lowercase key does something to the selected MR or to the app:
  open it, copy it, change its reviewers, refresh, sort.
- **Shift narrows or switches.** A Shift key changes *what the board shows*: a filter (`S`,
  `I`, `A`, `R`) or a view (`L`). Pressing it again undoes it, so a Shift key is safe to
  try.
- **Open ticket moves from `J` to `O`**, next to `o` for "open MR". Both open actions share
  a key.
- **Undraft becomes menu-only.** It writes to GitLab and is rare, so it loses its direct
  key and stays reachable from the actions menu, behind its existing confirmation.
- **A panel closes with the key that opened it, and `esc` goes back exactly one level.**
  Panels that capture text are exempt from the opener rule, since the opener key is a
  character the user may be typing.
- **`↵` has one meaning per kind of screen**: it saves in an editor and goes deeper when
  navigating.
- **A confirm dialog is two buttons**, the verb and Cancel (2026-12-07). It opens on the
  verb, so `q` then `↵` still quits; `←`, `→` and `tab` move the focus and `↵` presses the
  focused button. `y`, `n` and `esc` answer directly whatever has the focus.
- **`q` only quits mrboard, behind a "Quit mrboard?" confirmation.** It is never a close or
  back key. `ctrl+c` quits at once from anywhere.
- **Any action that writes outside mrboard always confirms**: GitLab, Teams and Homebrew
  (self-update). One stray key must not make a public change. An editor's own save (the
  reviewer editor, the batch preview's apply) is that confirmation: the user has just
  composed the change on that screen and `↵` commits it.
- **The footer shows entry keys plus `space actions`.** Entry keys are the ones that open
  another screen. Keys acting on the selected MR live in the menu, so the status line
  never has to advertise them.

### Settled decisions

These were surfaced to the owner and accepted on 2026-12-05. Changing one means a new ADR.

1. **`q` only quits mrboard**, behind a confirmation, from the board and from every layer
   above it (see #135, PR #138). It does not close the top layer and it does not go back.
2. **`?` is not available over a confirm dialog.** A confirm dialog is modal: it answers to
   its own keys alone. Help over a question the user must answer would bury the question.
3. **There is no `q q` fast quit.** `q` is inert inside any confirm dialog, the quit dialog
   included. A user who wants to leave at once presses `ctrl+c`.

### The actions menu

`space` opens a popup listing every action for the selected MR, on the board, in details
and in Review Load. It does nothing when no MR is selected, so the menu is never empty.

- **Rows come from the registry, never from a list.** An `Action` carries an optional menu
  group (`open`, `review`, `filter`, `commands`). The menu lists the actions of the layer
  it was opened from that carry a group, plus the configured custom commands, which are
  built into the `commands` group. Marking an action with a group is the only step needed
  to add it to the menu. An action that actually fires on a key press is listed once: a
  configured command that takes over a board key replaces that board action's row, as it
  does everywhere else.
- **Each row shows its group, its direct key and its label.** Using the menu teaches the
  direct keys.
- **Unavailable actions are listed dimmed, with their reason**, from the same availability
  model the help uses. The menu does not re-derive availability.
- **A row runs by its direct key, or by `↵` on the highlighted row** (`↑↓` moves). `space`
  and `esc` close the menu.
- **Running an action goes through one shared path.** The menu emits a "run an action"
  message carrying the action's raw key. The root model closes the menu and dispatches that
  key to the layer the menu was opened from, exactly as if the user had pressed it there.
  Every action therefore keeps exactly one implementation: the handler its own key reaches.
  An unavailable action answers with its reason in a toast, because that is what its key
  does everywhere. The help's Keys tab (#146) runs actions through this same message.
- **The menu is not modal.** It answers to its own keys and to each row's key, but `q`
  still asks to quit and `?` still opens help above it. Cancelling either returns to the
  menu.
- **The menu has its own context on the stack**, so the footer shows its keys while it is
  open. A row's key may never be one the menu itself answers to (`↑`, `↓`, `↵`, `space`,
  `esc`); a test enforces it.
- **Navigation is not a row.** `↵` (details) is not listed: inside the menu `↵` already
  means "run the highlighted row".
- **An action may have no direct key.** The menu dispatches by key, so a menu-only action
  (undraft) is built with a *menu-only key*: a raw key named `menu:<label>`, which no
  terminal sends. The action is still found by key, its handler is the one every action
  has, an unavailable one still answers with its reason, and nothing can reach it from the
  keyboard but the menu. The menu shows such a row with no key, and help and the generated
  reference show `menu` in the key column. This keeps the single dispatch path rather than
  adding a second one for rows without a key.

### Rollout

The grammar is a rule for the whole keymap, and applying it rebinds keys people already
use, so it is applied separately from the menu that makes it discoverable.

| Ticket | What it does |
|---|---|
| #144 | This ADR and the actions menu. No key is rebound. |
| #145 | Applies the grammar: `J` → `O`, undraft menu-only, opener-closes-panel, the footer rework, clearing keys in the header filter bar, and the registry tests that check the rules across every context. |
| #146 | Tabbed help (Keys, Legend), with `↵` in the Keys tab running through the shared run path. |

#145 applied the grammar. `J` became `O`, `U` was retired in favour of a menu-only
undraft, and the footer, the header's clearing keys and the registry tests followed. The
tests walk every registered context and check that:

- every context but a root screen binds `esc`;
- a context linked to its opener closes on that key, unless it captures text;
- every action marked as writing outside mrboard opens a confirmation;
- every Shift-letter key narrows or switches the board, or sits in a reviewed list of
  exceptions with its reason: `O` (open ticket), `L` (the load view's way back), `G`
  (diff bottom) and `T` (set team).

Each rule is a function over contexts and is tested against a context that breaks it.

## Consequences

- A user who forgets a letter presses `space` and finds it, dimmed with the missing
  setting when it is turned off.
- Adding an action to the menu is declarative. A new action on the selected MR appears in
  the menu, in the help and in the generated keybinding reference from one definition.
- Dispatching by key keeps one implementation per action, at the price that a menu row
  must have a key. An action without a direct key gets a menu-only key, so undraft stays
  listed and dispatched like every other row.
- `q` is a single, predictable key. Closing a layer is always `esc` or the opener key.

## Amendment (PR #167): the help is a reference, not a launcher

The help's Keys tab no longer runs actions; `↵` does nothing there. The tab lays the keys
out in columns across the card and `↑`/`↓` turn pages, so a per-row cursor has nothing to
move over. The actions menu is now the only panel that runs an action through
`runActionMsg`, and the sentences above that give the help's Keys tab that role, and #146's
row in the rollout table, describe the design as first shipped.
