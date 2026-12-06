// Command changelog builds the changelog from the entry files in the repository.
//
// It reads the entries directory and asks git which release tag first contains
// each one; every rule beyond that lives in internal/domain/changelog. Run it
// from the repository root, through the justfile.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ceffo/mrboard/internal/adapters/changelogadpt"
	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "changelog:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("changelog", flag.ContinueOnError)
	dir := fs.String("dir", "changes", "directory holding the entry files")
	format := fs.String("format", "markdown", "output format: markdown or json")
	notes := fs.String("notes", "", "print only this release's notes, e.g. v0.35.0")
	unreleased := fs.Bool("unreleased", false, "print only the notes of entries no release tag contains yet")
	if err := fs.Parse(args); err != nil {
		return err
	}

	entries, err := changelogadpt.LoadEntries(os.DirFS("."), *dir)
	if err != nil {
		return err
	}
	tags, err := changelogadpt.GitTags(ctx, ".", *dir, entries)
	if err != nil {
		return err
	}
	releases, err := changelog.Build(entries, tags)
	if err != nil {
		return err
	}

	if *unreleased {
		// The Unreleased bucket is the release with the empty version.
		body, ok := changelog.RenderNotes(releases, "")
		if !ok {
			body = "No unreleased entries.\n"
		}
		_, err = io.WriteString(out, body)
		return err
	}
	if *notes != "" {
		// A release can be tagged without entries (a refactor, or a change that opted
		// out), and it still needs a body.
		body, ok := changelog.RenderNotes(releases, *notes)
		if !ok {
			body = "No user-facing changes.\n"
		}
		_, err = io.WriteString(out, body)
		return err
	}
	switch *format {
	case "markdown":
		_, err = io.WriteString(out, changelog.RenderChangelog(releases))
	case "json":
		var b []byte
		if b, err = changelog.RenderJSON(releases); err == nil {
			_, err = out.Write(b)
		}
	default:
		err = fmt.Errorf("unknown format %q (want markdown or json)", *format)
	}
	return err
}
