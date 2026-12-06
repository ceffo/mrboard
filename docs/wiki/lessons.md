# Lessons from subagent runs

One dated entry per run that hit friction, with what would have made it easier.

- **2026-12-05**, #135 implementer: the single-slot overlay router cannot stack a confirm
  dialog over another layer; solved by a dedicated `Model.quitConfirm` field (PR #138).
- **2026-12-05**, #135 implementer: lint caught a >120-char line and a repeated `"esc"`
  literal; fixed in place. No environment change proposed.
