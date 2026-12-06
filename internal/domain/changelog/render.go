package changelog

import (
	"encoding/json"
	"strings"
)

const dateLayout = "2006-01-02"

// RenderNotes renders one release's entries, grouped by kind, as markdown
// suitable for a GitHub release body. It reports false when no release has the
// given version.
func RenderNotes(releases []Release, version string) (string, bool) {
	for _, r := range releases {
		if r.Version == version {
			return renderBody(r), true
		}
	}
	return "", false
}

// RenderChangelog renders every release as one markdown document.
func RenderChangelog(releases []Release) string {
	var b strings.Builder
	b.WriteString("# Changelog\n")
	if len(releases) == 0 {
		b.WriteString("\nNo changes recorded yet.\n")
		return b.String()
	}
	for _, r := range releases {
		b.WriteString("\n## " + heading(r) + "\n\n")
		b.WriteString(renderBody(r))
	}
	return b.String()
}

func heading(r Release) string {
	switch {
	case r.Unreleased():
		return "Unreleased"
	case r.Date.IsZero():
		return r.Version
	default:
		return r.Version + " - " + r.Date.Format(dateLayout)
	}
}

func renderBody(r Release) string {
	var b strings.Builder
	first := true
	for _, k := range Kinds() {
		wrote := false
		for _, e := range r.Entries {
			if e.Kind != k {
				continue
			}
			if !wrote {
				if !first {
					b.WriteString("\n")
				}
				b.WriteString("### " + k.Title() + "\n")
				wrote, first = true, false
			}
			b.WriteString("- " + e.Text + "\n")
		}
	}
	return b.String()
}

type bundle struct {
	Releases []releaseJSON `json:"releases"`
}

type releaseJSON struct {
	Version    string      `json:"version,omitempty"`
	Date       string      `json:"date,omitempty"`
	Unreleased bool        `json:"unreleased,omitempty"`
	Entries    []entryJSON `json:"entries"`
}

type entryJSON struct {
	Kind Kind     `json:"kind"`
	Text string   `json:"text"`
	Keys []string `json:"keys,omitempty"`
}

// RenderJSON renders the releases in the form the TUI bundles into the binary:
// an indented object with a "releases" list, newest first. Entry IDs are
// omitted, as they only exist to order and look up entries at build time.
func RenderJSON(releases []Release) ([]byte, error) {
	out := bundle{Releases: make([]releaseJSON, 0, len(releases))}
	for _, r := range releases {
		rj := releaseJSON{
			Version:    r.Version,
			Unreleased: r.Unreleased(),
			Entries:    make([]entryJSON, 0, len(r.Entries)),
		}
		if !r.Date.IsZero() {
			rj.Date = r.Date.Format(dateLayout)
		}
		for _, e := range r.Entries {
			rj.Entries = append(rj.Entries, entryJSON{Kind: e.Kind, Text: e.Text, Keys: e.Keys})
		}
		out.Releases = append(out.Releases, rj)
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}
