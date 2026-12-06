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
- **2026-12-05**, #140 implementer (PR #151): its test `TestAvailableKey_RaisesNoToast`
  pressed `J` with a fake Jira URL configured, and the test helper executed the returned
  command, so every `just check` on a Mac opened `jira.example.com` in the owner's real
  browser (the copy test likewise overwrote the real clipboard). The owner flagged it:
  "there is an agent trying to open fake jira pages. please don't". Fixed on PR #151 at
  `ceffo/mrboard@0ffda01`: browser and clipboard calls go through a `desktop` seam
  (`internal/tui/desktop.go`) that `TestMain` replaces with a recorder. The implementer
  brief now forbids pressing `o`, `J` or `c` in agent-tui and requires new desktop side
  effects to use the seam. Cause, not workaround: a test-only seam, enforced by
  `TestDesktop_IsTheRecorderInTests`.
- **2026-12-05**, retro on the #140 session (the first retro run): the `desktop` seam alone
  is not enough, since nothing stops a new call bypassing it and other packages were
  unchecked. Pursued as #152 (source-scan test plus a lint ban on real HTTP in tests) and
  #153 (demo switch without a Jira board, so agent-tui can verify "missing setting"
  paths). Dropped: a one-off `cd` slip, and BSD `sed` retries.
- **2026-12-05**, #152 implementer (PR #155): `forbidigo` matched nothing with
  `^net/http\.Get$`; it needs `^http\.(...)$` with `analyze-types: true`. It also found
  `go tool golangci-lint config verify` already reports an error about
  `goimports.local-prefixes` (pre-existing, not fixed).
- **2026-12-05**, #153 implementer (PR #154): `agent-tui run` takes no env option; use
  `agent-tui run env VAR=1 script`. Toasts expire before a slow screenshot.
- **2026-12-05**, #143 implementer (PR #156): goreleaser's snapshot mode skips the
  changelog step, which is the only reader of `--release-notes`, so snapshots prove
  nothing about release text; `changelog.disable: true` would publish empty bodies. The
  orchestrator previewed v0.36.0's notes with a temporary local tag (deleted, never
  pushed): `just release-notes <tag> <out>` only attributes entries once the tag exists.
- **2026-12-05**, #144 implementer (PR #157): the test helper `settle` drops
  second-level commands, so an action dispatched through `runActionMsg` never ran; it
  added `pressAndRun`. Started before the changelog gate existed but added its entry
  anyway, from ADR-0018.
- **2026-12-05**, #145 (PR #158) and #146 (PR #159) ran in parallel with split file
  scopes, yet still collided: a `keys.go` conflict, a cross-file `goconst` failure on
  shared test labels, and #158's registry rule test not knowing #159's new Legend
  context. Each PR was green alone. The orchestrator rebased the second PR, fixed it
  (`ceffo/mrboard@1ce904d`) and re-verified in agent-tui before merging. Lesson: CI on
  a branch never sees the combination; rebase-and-recheck the second of two parallel
  PRs before merging.
- **2026-12-05**: T3's `watch_pull_request` reported "checks already pass" right after a
  force-push, while the new head's checks were only queued. Verify the head SHA's checks
  with `gh pr view` before trusting a pass.
