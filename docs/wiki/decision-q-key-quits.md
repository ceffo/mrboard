# q only quits, behind a confirmation

- **2026-12-05**, the owner rejected a design where `q` closed the top layer (details,
  diff, settings, …) and only quit from the bare board: "it should only mean to quit the
  app and be guarded with a confirmation step".
- As of `ceffo/mrboard@98d0857` (PR #138, issue #135): `q` opens a "Quit mrboard?"
  dialog from the board, every layer above it and while loading. Cancelling returns to
  the layer with its state intact. `q` is inert inside any confirm dialog; text inputs
  still type it; `ctrl+c` quits immediately from anywhere.
- Implementation note, same commit: the quit dialog lives in `Model.quitConfirm`, outside
  the single-slot overlay router, because opening it through the router would replace the
  layer underneath.
- Open as of 2026-12-05: `?` is blocked over confirm dialogs, and `q q` is not a fast
  quit. Both are deliberate side effects, surfaced to the owner, not yet decided.
  *Superseded below.*
- **2026-12-05**, the owner accepted both as they are ("these are ok"): `?` stays
  blocked over confirm dialogs, and there is no `q q` fast quit.

Related: [discoverability plan](decision-discoverability-plan.md). The key grammar ADR
(#144) is expected to record this rule.
