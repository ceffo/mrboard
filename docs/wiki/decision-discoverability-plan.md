# Discoverability plan

- **2026-12-05**, the owner asked how to make mrboard's many features discoverable:
  status bar vs help, key-mapping logic, modal enter/exit, and an automatic, in-app
  changelog.
- Split into immediate safety fixes (#135, merged as PR #138 on 2026-12-05) and a spec,
  #136, broken into eight sub-issues with native blocked-by links:

  | # | Ticket | Blocked by |
  |---|---|---|
  | #140 | Unavailable actions explain why | #135 |
  | #141 | Changelog entries and builder | — |
  | #142 | Keybinding docs generated from the keymap | #135 |
  | #143 | Publish the changelog | #141 |
  | #144 | `space` actions menu (+ key grammar ADR) | #140 |
  | #145 | Apply the key grammar | #144 |
  | #146 | Tabbed help: Keys and Legend | #140, #144 |
  | #147 | What's new | #141, #146 |

- The owner judged a first 12-ticket breakdown "too fine"; eight vertical slices were
  approved (2026-12-05).
- Agreed test seams (2026-12-05): the TUI root `Model` (Update/View), keymap registry
  invariants over `AllContexts()`, and one pure changelog builder.
- Changelog design (spec #136): one agent-written entry file per PR; an entry's version
  is the first tag containing its commit, so CI never commits to `main`.

Related: [q only quits](decision-q-key-quits.md), [delivery workflow](workflow-delivery.md).

## Progress

- **2026-12-05**: #142 delivered as PR #149 (`docs/keybindings-reference.md` generated
  from `AllContexts()`, guarded by `TestKeybindingReferenceIsUpToDate`).
- **2026-12-05**: #141 delivered as PR #150. It records the entry format in ADR-0018
  (`changes/*.yml`, version by first containing tag), so the key-grammar ADR from #144
  takes the next free number. Building the changelog needs full history and tags; a
  shallow clone misattributes entries.
- **2026-12-05**: #140 merged (PR #151, v0.35.0), #152 and #153 (retro follow-ups,
  PRs #155, #154), #143 merged (PR #156), #144 merged (PR #157). v0.36.0 was the first
  release whose GitHub release body was built from `changes/*.yml` entries; the release
  run succeeded and the body matched the local preview.
- **2026-12-05**: #145 merged (PR #158, v0.37.0): `O` opens the ticket, `J` unbound,
  undraft menu-only via a synthetic `menu:<label>` key (ADR-0019). #146 merged (PR #159):
  help has Keys and Legend tabs, and `↵` runs a row through `runActionMsg`.
- **2026-12-10**: PR #167: the help card takes half the terminal each way, and its Keys tab
  became a read-only reference: keys in columns, `↑`/`↓` page, `↵` runs nothing. The
  actions menu is the one panel that runs actions (ADR-0019 amendment).
