package changelog

import (
	"strconv"
	"strings"
)

const (
	notesKindPrefix  = "### "
	notesEntryPrefix = "- "
)

// ParseNotes reads the form RenderNotes writes, a release's entries grouped
// under "### Kind" headings with one "- text" line each, back into entries. It
// is how a release published elsewhere (a GitHub release body) is read without
// the entry files that produced it. Anything it does not recognise is skipped:
// a body edited by hand, or written by something else, yields fewer entries,
// never an error.
func ParseNotes(body string) []Entry {
	var entries []Entry
	kind := Kind("")
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, notesKindPrefix):
			kind = Kind(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, notesKindPrefix))))
		case kind.Valid() && strings.HasPrefix(line, notesEntryPrefix):
			e := Entry{Kind: kind, Text: strings.TrimSpace(strings.TrimPrefix(line, notesEntryPrefix))}
			if e.Validate() == nil {
				entries = append(entries, e)
			}
		}
	}
	return entries
}

// RenderPlain renders releases for a prompt that cannot style text: a version
// line per release, then one "Kind: text" line per entry, a blank line between
// releases. At most maxLines lines are written, a final line counting the
// entries left out; zero or less means no limit.
func RenderPlain(releases []Release, maxLines int) string {
	var lines []string
	for i, r := range releases {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, heading(r))
		for _, e := range r.Entries {
			lines = append(lines, "  "+e.Kind.Title()+": "+e.Text)
		}
	}
	if maxLines > 0 && len(lines) > maxLines {
		hidden := 0
		for _, l := range lines[maxLines-1:] {
			if strings.HasPrefix(l, "  ") {
				hidden++
			}
		}
		lines = append(lines[:maxLines-1], "  … and "+plural(hidden, "more change"))
	}
	return strings.Join(lines, "\n")
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
