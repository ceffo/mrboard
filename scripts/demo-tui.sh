#!/bin/zsh
# Entry point for demo mode: launches the board against the built-in dataset.
# Used both by `just demo` (via demo/mrboard.tape) and by agent-tui.
#
# PATH is scrubbed deliberately. The diff view resolves an external differ once,
# in a package init(), with no runtime override — so whether one is installed
# changes how diffs render. Pinning PATH keeps a recording reproducible on any
# machine. Running `mrboard --demo` directly with a differ installed is still
# correct, just a different (nicer) rendering than the recorded GIF.
#
# An optional first argument names the dataset to run against instead of the
# default one the recording uses: `scripts/demo-tui.sh reviewers`.
#
# MRBOARD_DEMO_NO_JIRA=1 clears the demo's Jira board (and nothing else), so the
# "unavailable because a setting is missing" paths show up. The variable is read
# by the binary and inherited through the exec below; the PATH scrub leaves it alone.
cd "$(dirname "$0")/.." || exit 1
export PATH=/usr/bin:/bin
args=(--demo)
[[ -n $1 ]] && args+=(--demo-fixture "$1")
exec ./bin/mrboard "${args[@]}"
