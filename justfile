# this justfile lists all the commands that can be run in this project, and how to run them
#

_default:
  @just --choose 

# generates the changelog the binary embeds (git-ignored), from the entry files in changes/
# built beside the target and moved into place, so a failed run never leaves a half-written bundle
# run by `build` and by goreleaser's before hook
changelog-bundle:
  #!/usr/bin/env bash
  set -euo pipefail
  out=internal/adapters/changelogbundle/bundle/changelog.json
  go run ./cmd/changelog --format json > "$out.tmp"
  mv "$out.tmp" "$out"

# builds the cli binary and puts it in the bin directory
build: changelog-bundle
  go build -ldflags "-X github.com/ceffo/mrboard/internal/cmd/mrboard.Version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)" -o ./bin/mrboard ./cmd/mrboard/...

# runs unit tests for the project
test:
  go test -v ./...

# runs linting on the project using golangci-lint
# `go tool` builds the version go.mod records, so local and CI lint identically
lint:
  go tool golangci-lint run --allow-parallel-runners --timeout 5m

# formats the code using golangci-lint's fmt command
fmt:
  go tool golangci-lint fmt

# reports formatting that fmt would apply, without applying it
fmt-check:
  go tool golangci-lint fmt --diff

# takes the newest release of each dev tool and records it in go.mod
# rerun `just generate` afterwards: a mockery bump changes the generated mocks
tools-update:
  go get -tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
  go get -tool github.com/vektra/mockery/v3@latest
  go mod tidy
  go tool golangci-lint --version

# checks the release scripts' own logic — the PR title → version bump mapping
scripts-test:
  bash scripts/next-version.sh --self-test

# runs all checks for the project required before any commit or pull request
check: fmt lint build test scripts-test

# the CI form of `check`: fails on unformatted code instead of reformatting it
check-ci: fmt-check lint build test scripts-test

# run the tui
run: build
  @./bin/mrboard

# run the tui with debug log level 
run-debug: build
  @./bin/mrboard --log-level debug

# fetch calls the fetch command
fetch: build
  @./bin/mrboard fetch

# run the tui against the built-in demo dataset (no config, token, or network)
demo-run: build
  @./scripts/demo-tui.sh

# re-records the README GIF from the working tree — footer reads "…-dirty" (requires vhs)
demo:
  bash scripts/record-demo.sh

# re-records the README GIF from a clean checkout of a tag, so the footer reads
# a real released version rather than "<tag>-N-g<sha>-dirty"
demo-release ref:
  bash scripts/record-demo.sh {{ref}}


# render sample cards to stdout for visual style verification (pipe to a colour-capable terminal)
preview-card:
  go test ./internal/tui/ -run TestCardPreview -v 2>/dev/null

# regenerates all mocks from .mockery.yml
generate:
  go tool mockery

# regenerates docs/keybindings-reference.md from the keymap registry
# rerun after changing any binding in internal/tui/keys.go; `just test` fails while it is stale
keybindings-docs:
  go test ./internal/tui -run TestKeybindingReferenceIsUpToDate -update-keybinding-reference

# bumps version, tags, and pushes to trigger a release
# no args: interactive prompt (patch|minor|major) with a live version preview
# with args: forwarded as-is, e.g. `just release patch --force`
# merging a feat/fix PR releases on its own — this is for a major, or a re-run
release *args:
  bash scripts/release.sh {{args}}

# prints the full changelog as markdown, built from the entry files in changes/
# `--format json` prints the form the binary bundles; `--notes vX.Y.Z` one release;
# `--unreleased` the entries no release tag contains yet; with no flag, the full history as markdown
changelog *args:
  @go run ./cmd/changelog {{args}}

# writes one release's notes (its changelog entries, grouped by kind) to a file
# the release workflow hands that file to goreleaser; needs the tags and full history
release-notes $tag $out:
  @go run ./cmd/changelog --notes "$tag" > "$out"

# prints the bump, version, whether the title needs a changelog entry, and the notes it would ship
release-preview $title:
  #!/usr/bin/env bash
  set -euo pipefail
  plan=$(bash scripts/next-version.sh --plan "$title")
  printf '%s\n' "$plan"
  echo "entry_required=$(bash scripts/next-version.sh --needs-entry "$title")"
  echo
  if [ "$(printf '%s\n' "$plan" | sed -n 's/^version=//p')" = none ]; then
    echo "Nothing ships. These entries wait for the next release:"
  else
    echo "Release notes:"
  fi
  echo
  go run ./cmd/changelog --unreleased

# fails a PR title that needs a changelog entry the diff lacks, or any invalid entry (CI runs it)
changelog-gate $title $base:
  @go run ./cmd/changelog --format json > /dev/null
  @bash scripts/changelog-gate.sh "$title" "$base"
