# Delivery workflow

- **2026-12-05**, the owner set the orchestrator's role: "you're the orchestrator. merge
  when PRs are ready … get the backlog done".
- As practised from 2026-12-05: each ticket gets its own background implementer
  (Claude Sonnet, fresh context, own worktree, `tdd` skill), which opens one PR to
  `main` and does not merge. The orchestrator merges (squash) once `check` is green.
- Each merge to `main` releases per ADR-0011, so the PR title's conventional type is a
  release decision; implementers run `just release-preview` and report the level.
- This deliberately differs from the `implement-spec` skill's single integration branch:
  the owner asked for PRs merged as they become ready.
- The shared implementer brief lived in the session scratchpad on 2026-12-05; if it
  proves stable it should move into the repo.

Related: [lessons](lessons.md), [fleet retired](decision-fleet-retired.md).
