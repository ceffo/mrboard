# Lessons from subagent runs

One dated entry per run that hit friction, with what would have made it easier.

- **2026-12-05**, #135 implementer: the single-slot overlay router cannot stack a confirm
  dialog over another layer; solved by a dedicated `Model.quitConfirm` field (PR #138).
- **2026-12-05**, #135 implementer: lint caught a >120-char line and a repeated `"esc"`
  literal; fixed in place. No environment change proposed.
- **2026-12-05**, #142 implementer (PR #149): a bare `sleep` before checking CI was
  blocked by the harness; it checked once instead. No change needed — the orchestrator
  owns CI waits.
- **2026-12-05**, #141 implementer (PR #150): `goconst` flagged repeated version
  literals in tests, and a blanket constant substitution also rewrote an expected JSON
  string, breaking a test; reverted those lines. It also edited the justfile with a bare
  `python3` one-off, against the agent rule to use `~/.claude/.venv`.
