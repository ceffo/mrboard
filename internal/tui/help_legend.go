package tui

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/mrboard/internal/domain"
)

// The help's Legend tab explains what the board draws. Every sample is drawn by
// the board's own renderer or from its own style, and the rows are generated
// from the same enumerations the board draws from (reviewer states, the
// header's filter segments, the issue-type icons), so a legend entry cannot
// show something the board does not, and the tests fail when the board draws
// something the legend does not cover.

const (
	// legendSampleReviewer is the username on the reviewer pills the legend draws.
	legendSampleReviewer = "name"
	// legendSampleBox is the content of the bordered card samples.
	legendSampleBox = "!42"
	// legendSampleShown and legendSampleTotal are the header count the legend draws.
	legendSampleShown, legendSampleTotal = 12, 30
	// legendGap separates a sample from its description.
	legendGap = "  "
	// legendSampleWait and legendSampleReady are the durations on the waiting and
	// ready-to-merge samples.
	legendSampleWait  = 48 * time.Hour
	legendSampleReady = 24 * time.Hour
	// unknownStateName is what domain.ReviewerState.String reports for a value
	// outside the enumeration.
	unknownStateName = "unknown"
)

// legendSampleFilter is the header filter state the legend draws: every
// segment the header can show.
var legendSampleFilter = headerFilterState{
	Mine: true, Sprint: true, Ticket: "ABC-123", Author: "alex",
	Columns: 1, Assignees: 1, Reviewers: 1, Tickets: 1,
}

// legendEntry is one legend row: a sample drawn like the board draws it, and
// what it means. covers names what the entry accounts for, so the tests can
// check the legend against the board's definitions.
type legendEntry struct {
	covers []string
	sample string // may span several lines
	text   string
}

// legendSection is a titled group of legend rows.
type legendSection struct {
	title   string
	entries []legendEntry
}

func legendGlyphID(glyph string) string { return "glyph:" + glyph }

func legendReviewerID(s domain.ReviewerState) string { return "reviewer:" + s.String() }

func legendSegmentID(p headerPiece) string { return "segment:" + strconv.Itoa(int(p)) }

// legendIssueTypeID names an issue type; the empty name is the icon drawn
// while the type is not known yet.
func legendIssueTypeID(name string) string { return "issuetype:" + name }

const legendCountID = "count"

// allReviewerStates lists every reviewer state the domain defines.
func allReviewerStates() []domain.ReviewerState {
	var states []domain.ReviewerState
	for s := domain.ReviewerNotStarted; s.String() != unknownStateName; s++ {
		states = append(states, s)
	}
	return states
}

// legendReviewerText says what each reviewer state means for the review.
var legendReviewerText = map[domain.ReviewerState]string{
	domain.ReviewerNotStarted:        "not started",
	domain.ReviewerCommented:         "left comments: the author's move",
	domain.ReviewerReReviewRequested: "asked to look again: the reviewer's move",
	domain.ReviewerApproved:          "approved",
	domain.ReviewerRequestedChanges:  "asked for changes: the author's move",
}

// legendSegmentText says what each header filter segment means.
var legendSegmentText = map[headerPiece]string{
	pieceMine:      "only your MRs (@name once a point of view is set)",
	pieceSprint:    "only the active sprint's MRs",
	pieceTicket:    "only MRs of this ticket",
	pieceAuthor:    "only MRs by this author",
	pieceColumns:   "N columns hidden",
	pieceAssignees: "N assignees hidden",
	pieceReviewers: "N reviewers hidden",
	pieceTickets:   "N ticket IDs hidden, “no ID” counting as one",
}

// legendSections builds the legend's content.
func (h helpModalWidget) legendSections() []legendSection {
	return []legendSection{
		{title: "Card", entries: h.cardEntries()},
		{title: "Reviewers", entries: h.reviewerEntries()},
		{title: "Selection", entries: h.selectionEntries()},
		{title: "Header filter", entries: h.headerEntries()},
	}
}

func (h helpModalWidget) cardEntries() []legendEntry {
	s := h.styles
	card := cardWidget{styles: s}

	entries := []legendEntry{
		{
			covers: []string{legendGlyphID(glyphWaiting)},
			sample: s.CardAuthor.Render(withWait("alex", glyphWaiting, legendSampleWait)),
			text:   "the author owes a reply, for this long",
		},
		{
			covers: []string{legendGlyphID(glyphReady)},
			sample: s.CardAuthor.Render(withWait("alex", glyphReady, legendSampleReady)),
			text:   "ready to merge, for this long",
		},
	}

	types := slices.Sorted(maps.Keys(defaultIssueTypeIcons))
	icons := make([]string, len(types))
	covers := make([]string, len(types))
	for i, name := range types {
		icons[i] = h.iconResolver.Resolve(name)
		covers[i] = legendIssueTypeID(name)
	}
	entries = append(entries,
		legendEntry{
			covers: covers,
			sample: s.CardMeta.Render(strings.Join(icons, " ")),
			text:   "issue type: " + strings.Join(types, " · "),
		},
		legendEntry{
			covers: []string{legendIssueTypeID("")},
			sample: s.CardMeta.Render(h.iconResolver.Resolve("")),
			text:   "issue type not known yet",
		},
	)

	entries = append(entries, h.ageEntries(card)...)

	ready := domain.MergeRequest{Phase: domain.PhaseReadyToMerge}
	mergeable, blocked := ready, ready
	mergeable.DetailedMergeStatus = detailedMergeStatusMergeable
	return append(entries,
		legendEntry{
			covers: []string{"title:mergeable"},
			sample: cardWidget{styles: s, mr: mergeable}.titleStyle().Render("title"),
			text:   "ready, and GitLab says it can merge",
		},
		legendEntry{
			covers: []string{"title:blocked"},
			sample: cardWidget{styles: s, mr: blocked}.titleStyle().Render("title"),
			text:   "ready, but GitLab blocks the merge",
		},
	)
}

// ageEntries explain the colours of the time a card has been open, naming the
// thresholds the board uses.
func (h helpModalWidget) ageEntries(card cardWidget) []legendEntry {
	warn, urgent := h.styles.LifetimeWarn, h.styles.LifetimeError
	sample := func(d time.Duration) string {
		return card.durationStyle(d).Render(withNBSP(domain.FormatDuration(d)))
	}
	ok := legendEntry{covers: []string{"age:ok"}, sample: sample(time.Hour), text: "open for a short while"}
	if warn > 0 {
		ok.text = "open for less than " + domain.FormatDuration(warn)
	}
	entries := []legendEntry{ok}
	if warn > 0 {
		entries = append(entries, legendEntry{
			covers: []string{"age:warning"}, sample: sample(warn),
			text: "open for " + domain.FormatDuration(warn) + " or more",
		})
	}
	if urgent > 0 {
		entries = append(entries, legendEntry{
			covers: []string{"age:urgent"}, sample: sample(urgent),
			text: "open for " + domain.FormatDuration(urgent) + " or more",
		})
	}
	return entries
}

// reviewerEntries draws one pill per reviewer state with the card's own pill
// renderer. A required approver who has not started is the only not-started
// pill with an icon, so that state has a row for each.
func (h helpModalWidget) reviewerEntries() []legendEntry {
	card := cardWidget{styles: h.styles}
	pill := func(s domain.ReviewerState, approver bool) string {
		info := domain.ReviewerInfo{Username: legendSampleReviewer, State: s, IsApprover: approver}
		return card.renderPill(info, time.Time{})
	}
	var entries []legendEntry
	for _, s := range allReviewerStates() {
		approver := s == domain.ReviewerNotStarted
		covers := []string{legendReviewerID(s)}
		if icon := reviewerIcon(s, approver); icon != "" {
			covers = append(covers, legendGlyphID(icon))
		}
		text := legendReviewerText[s]
		if approver {
			text = "required approver, " + text + "; the time is how long it has waited"
		}
		entries = append(entries, legendEntry{covers: covers, sample: pill(s, approver), text: text})
		if approver {
			entries = append(entries, legendEntry{
				covers: []string{legendReviewerID(s)},
				sample: pill(s, false),
				text:   "plain reviewer, " + legendReviewerText[s] + ": no icon",
			})
		}
	}
	return entries
}

func (h helpModalWidget) selectionEntries() []legendEntry {
	return []legendEntry{
		{
			covers: []string{"border:selected"},
			sample: h.styles.CardFocused.Render(legendSampleBox),
			text:   "the selected card",
		},
		{
			covers: []string{"border:selected-inactive"},
			sample: h.styles.CardFocusedInactive.Render(legendSampleBox),
			text:   "the selected card while the detail panel has the keyboard",
		},
	}
}

func (h helpModalWidget) headerEntries() []legendEntry {
	hw := newHeaderWidget(h.styles)
	hw.SetFilterState(legendSampleTotal, legendSampleFilter)

	entries := []legendEntry{{
		covers: []string{legendCountID},
		sample: hw.renderFilterCount(legendSampleShown, legendSampleTotal),
		text:   "MRs shown out of those fetched; the slash means a filter is on",
	}}
	for _, seg := range hw.filterSegments() {
		entries = append(entries, legendEntry{
			covers: []string{legendSegmentID(seg.piece)},
			sample: hw.renderSegment(seg),
			text:   legendSegmentText[seg.piece],
		})
	}
	return entries
}

// legendLines draws the Legend tab's full body, one string per screen line:
// the sections in order, their samples aligned in one column.
func (h helpModalWidget) legendLines() []string {
	sections := h.legendSections()
	sampleW := 0
	for _, s := range sections {
		for _, e := range s.entries {
			sampleW = max(sampleW, lip.Width(e.sample))
		}
	}

	var lines []string
	for i, s := range sections {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, h.styles.HelpSection.Render(s.title))
		for _, e := range s.entries {
			row := lip.JoinHorizontal(lip.Center, padBlock(e.sample, sampleW), legendGap, h.styles.HelpLabel.Render(e.text))
			lines = append(lines, strings.Split(row, "\n")...)
		}
	}
	return lines
}

// padBlock pads every line of the block to w display columns.
func padBlock(block string, w int) string {
	lines := strings.Split(block, "\n")
	for i, l := range lines {
		lines[i] = l + strings.Repeat(" ", w-lip.Width(l))
	}
	return strings.Join(lines, "\n")
}
