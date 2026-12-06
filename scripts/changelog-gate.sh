#!/usr/bin/env bash
# The PR gate for changelog entries: fails a PR whose title needs an entry but whose
# diff adds none. Run through `just changelog-gate`, from the repository root.
#
# Usage:
#   changelog-gate.sh "<PR title>" <base-ref>
#
# Which titles need an entry is scripts/next-version.sh's decision (--needs-entry);
# this script only looks for an added entry file in <base-ref>...HEAD. The base needs
# its merge base in the history, so a shallow clone gives a wrong answer.
set -euo pipefail

[[ $# -eq 2 ]] || {
  sed -e '1d' -e '/^[^#]/,$d' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//' >&2
  exit 1
}
title=$1
base=$2

if [[ "$(bash scripts/next-version.sh --needs-entry "$title")" == no ]]; then
  echo "No changelog entry required for: $title"
  exit 0
fi

# Only an added file counts: editing an old entry announces nothing new.
added=$(git diff --name-only --diff-filter=A "$base...HEAD" -- 'changes/*.yml')
if [[ -z "$added" ]]; then
  echo "::error title=Changelog entry missing::'$title' needs a changelog entry. Add changes/<branch>.yml (see docs/development.md), or put [no changelog] in the title."
  echo "'$title' needs a changelog entry and the diff against $base adds none." >&2
  echo "Add changes/<branch>.yml (slashes in the branch name become dashes), or put [no changelog] in the title." >&2
  exit 1
fi

echo "Changelog entry added:"
printf '  %s\n' $added
