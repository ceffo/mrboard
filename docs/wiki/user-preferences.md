# User preferences

Dated statements of how the owner wants agents to work on mrboard. Binding repo rules
live in `AGENTS.md`; this page records preferences expressed in conversation.

- **2026-12-05**: implementation work goes to Claude Sonnet subagents.
- **2026-12-05**: ticket breakdowns should be vertical slices, not fine-grained steps.
- **2026-12-05**: the orchestrator merges PRs itself once they are ready.
- **2026-12-05**: the orchestrator's wiki lives in `docs/wiki/` in the repo.
- **2026-12-05**: do not edit the global `~/.claude/CLAUDE.md` for now.
- **2026-12-05**: agents and tests must never open pages in the owner's browser (or
  otherwise act on their desktop). See [lessons](lessons.md).
