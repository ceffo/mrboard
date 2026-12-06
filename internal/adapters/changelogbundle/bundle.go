// Package changelogbundle carries the changelog inside the binary.
//
// The build generates bundle/changelog.json from the entry files (`just
// changelog-bundle`, run by `just build` and by goreleaser's before hook), and
// this package embeds it, so a release shows its own history offline. The file is
// git-ignored; bundle/.gitkeep keeps the directory embeddable on a checkout that
// has not generated it, and such a build carries an empty changelog. See
// docs/adr/0018-changelog-entries.md.
package changelogbundle

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

const (
	dir      = "bundle"
	fileName = "changelog.json"
)

// all: keeps the directory embeddable while it holds only the dotfile.
//
//go:embed all:bundle
var embedded embed.FS

// Load returns the bundled changelog, newest release first, Unreleased on top
// when the build had any. A build that generated no bundle has no releases.
func Load() ([]changelog.Release, error) {
	sub, err := fs.Sub(embedded, dir)
	if err != nil {
		return nil, fmt.Errorf("changelogbundle: %w", err)
	}
	return load(sub)
}

func load(fsys fs.FS) ([]changelog.Release, error) {
	data, err := fs.ReadFile(fsys, fileName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("changelogbundle: %w", err)
	}
	return changelog.ParseJSON(data)
}
