# Agents dev fleet retired

- **2026-12-05**, the owner stopped using the agents-dev-fleet approach for mrboard and
  asked for it, beads and ralph-tui to be removed.
- Done in PR #139 (issue #137), merged 2026-12-05 as `ceffo/mrboard@a15c25a`: removed
  `.claude/fleet.env`, `docs/agent-workflow.md`, `.beads/`, `.ralph-tui/` and `just gate`;
  tracker docs rewritten for `gh`. The `status:*` labels were deleted the same day.
- Consequence: `tracker.sh` no longer exists; agents use `gh issue` / `gh api` directly
  (sub-issues and blocked-by take the issue's database id, not its number).
