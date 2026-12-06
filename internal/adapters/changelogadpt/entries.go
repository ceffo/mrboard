// Package changelogadpt reads changelog entries from disk and asks git which
// release tag first contains each of them. The rules that turn entries into
// releases live in internal/domain/changelog.
package changelogadpt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

// EntryExt is the extension of an entry file.
const EntryExt = ".yml"

type entryFile struct {
	Kind    string   `yaml:"kind"`
	Text    string   `yaml:"text"`
	Keys    []string `yaml:"keys"`
	Version string   `yaml:"version"`
}

// ParseEntry decodes and validates one entry file. name is the file's path, used
// in every error and, without its directory and extension, as the entry ID.
func ParseEntry(name string, data []byte) (changelog.Entry, error) {
	var f entryFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return changelog.Entry{}, fmt.Errorf("%s: %w", name, err)
	}
	e := changelog.Entry{
		ID:      strings.TrimSuffix(path.Base(name), path.Ext(name)),
		Kind:    changelog.Kind(strings.TrimSpace(f.Kind)),
		Text:    strings.TrimSpace(f.Text),
		Keys:    f.Keys,
		Version: strings.TrimSpace(f.Version),
	}
	if err := e.Validate(); err != nil {
		return changelog.Entry{}, fmt.Errorf("%s: %w", name, err)
	}
	return e, nil
}

// LoadEntries parses every entry file directly inside dir, ordered by file name.
// Files without the entry extension, such as a README, are ignored. One invalid
// file fails the whole load, so a bad entry can never be silently dropped.
func LoadEntries(fsys fs.FS, dir string) ([]changelog.Entry, error) {
	files, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read entries: %w", err)
	}
	var entries []changelog.Entry
	for _, f := range files {
		if f.IsDir() || path.Ext(f.Name()) != EntryExt {
			continue
		}
		name := path.Join(dir, f.Name())
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		e, err := ParseEntry(name, data)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}
