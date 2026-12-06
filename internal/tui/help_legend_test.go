package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
)

// firstSymbolRune is the lowest code point of the arrows, dingbats and emoji a
// card glyph is drawn from; ASCII and the typographic punctuation below it are
// not glyphs.
const firstSymbolRune = 0x2190

// legendWidget is the help widget the legend tests read, sized to show it whole.
func legendWidget() helpModalWidget {
	w := newHelpModalWidget(NewStyles(LoadThemeByName("default"), true), NewIssueTypeIconResolver(nil))
	w.SetSize(200, 200)
	return w
}

// legendCovers is every id some legend entry covers.
func legendCovers(w helpModalWidget) []string {
	var ids []string
	for _, s := range w.legendSections() {
		for _, e := range s.entries {
			ids = append(ids, e.covers...)
		}
	}
	return ids
}

func legendText(w helpModalWidget) string { return ansi.Strip(strings.Join(w.legendLines(), "\n")) }

// cardGlyphConsts parses card.go and returns its glyph constants and the
// inline symbol literals found outside them.
func cardGlyphConsts(t *testing.T) (glyphs map[string]string, inline []string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "card.go", nil, 0)
	require.NoError(t, err)

	glyphs = map[string]string{}
	inGlyphConst := map[*ast.BasicLit]bool{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				lit, isLit := vs.Values[i].(*ast.BasicLit)
				if !strings.HasPrefix(name.Name, "glyph") || !isLit || lit.Kind != token.STRING {
					continue
				}
				value, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				glyphs[name.Name] = value
				inGlyphConst[lit] = true
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || inGlyphConst[lit] {
			return true
		}
		if value, err := strconv.Unquote(lit.Value); err == nil && strings.ContainsFunc(value, isSymbolRune) {
			inline = append(inline, lit.Value)
		}
		return true
	})
	return glyphs, inline
}

func isSymbolRune(r rune) bool { return r >= firstSymbolRune }

// --- drift guards: the legend cannot fall behind the board ---

func TestLegend_EveryCardGlyphHasAnEntry(t *testing.T) {
	glyphs, _ := cardGlyphConsts(t)
	require.NotEmpty(t, glyphs, "card.go declares its glyphs as glyph* constants")
	covers := legendCovers(legendWidget())

	for name, glyph := range glyphs {
		assert.Contains(t, covers, legendGlyphID(glyph), "%s (%s) has no legend entry", name, glyph)
	}
}

func TestLegend_CardDrawsNoGlyphOutsideItsGlyphConstants(t *testing.T) {
	_, inline := cardGlyphConsts(t)

	assert.Empty(t, inline, "card.go draws these symbols inline: declare each as a glyph* constant")
}

func TestLegend_EveryReviewerStateHasAnEntryWithText(t *testing.T) {
	w := legendWidget()
	covers := legendCovers(w)
	states := allReviewerStates()
	require.Len(t, states, 5, "the domain defines five reviewer states")

	for _, s := range states {
		assert.Contains(t, covers, legendReviewerID(s), "reviewer state %s has no legend entry", s)
	}
	for _, sec := range w.legendSections() {
		for _, e := range sec.entries {
			assert.NotEmpty(t, e.text, "legend entry %v has no description", e.covers)
		}
	}
}

func TestLegend_DrawsTheIconTheCardDrawsForEveryReviewerState(t *testing.T) {
	text := legendText(legendWidget())

	for _, s := range allReviewerStates() {
		for _, approver := range []bool{true, false} {
			if icon := reviewerIcon(s, approver); icon != "" {
				assert.Contains(t, text, icon, "%s (approver=%v)", s, approver)
			}
		}
	}
}

func TestLegend_EveryHeaderFilterSegmentHasAnEntry(t *testing.T) {
	w := legendWidget()
	covers := legendCovers(w)

	// Every field of the header's filter state set: each segment the header can
	// draw shows up, including any added later.
	var full headerFilterState
	v := reflect.ValueOf(&full).Elem()
	for i := range v.NumField() {
		switch v.Field(i).Kind() {
		case reflect.Bool:
			v.Field(i).SetBool(true)
		case reflect.String:
			v.Field(i).SetString("x")
		case reflect.Int:
			v.Field(i).SetInt(1)
		default:
			require.Failf(t, "unhandled field", "headerFilterState.%s", v.Type().Field(i).Name)
		}
	}
	hw := newHeaderWidget(w.styles)
	hw.SetFilterState(1, full)
	segments := hw.filterSegments()
	require.NotEmpty(t, segments)

	for _, s := range segments {
		assert.Contains(t, covers, legendSegmentID(s.piece), "header segment %q has no legend entry", s.text)
	}
}

func TestLegend_EveryIssueTypeIconHasAnEntry(t *testing.T) {
	w := legendWidget()
	text := legendText(w)
	covers := legendCovers(w)

	for name, icon := range defaultIssueTypeIcons {
		assert.Contains(t, covers, legendIssueTypeID(name))
		assert.Contains(t, text, icon)
	}
	assert.Contains(t, covers, legendIssueTypeID(""), "the icon of a type not loaded yet")
	assert.Contains(t, text, unknownIssueTypeIcon)
}

func TestLegend_ShowsConfiguredIssueTypeIcons(t *testing.T) {
	w := newHelpModalWidget(NewStyles(LoadThemeByName("default"), true),
		NewIssueTypeIconResolver(map[string]string{issueTypeBug: "BUG"}))
	w.SetSize(200, 200)

	text := legendText(w)

	assert.Contains(t, text, "BUG")
	assert.NotContains(t, text, defaultIssueTypeIcons[issueTypeBug], "an overridden icon is the one the card draws")
}

// --- drawn with the board's own definitions ---

func TestLegend_ReviewerSamplesAreDrawnByTheCardsPillRenderer(t *testing.T) {
	w := legendWidget()
	lines := strings.Join(w.legendLines(), "\n")

	for _, s := range allReviewerStates() {
		pill := cardWidget{styles: w.styles}.renderPill(domain.ReviewerInfo{
			Username: legendSampleReviewer, State: s, IsApprover: s == domain.ReviewerNotStarted,
		}, time.Time{})
		assert.Contains(t, lines, pill, "reviewer state %s", s)
	}
}

func TestLegend_HeaderSegmentsAreDrawnWithTheHeadersStyles(t *testing.T) {
	w := legendWidget()
	lines := strings.Join(w.legendLines(), "\n")
	hw := newHeaderWidget(w.styles)
	hw.SetFilterState(1, legendSampleFilter)

	segments := hw.filterSegments()
	require.NotEmpty(t, segments)
	for _, s := range segments {
		assert.Contains(t, lines, hw.renderSegment(s), "segment %q", s.text)
	}
}

func TestLegend_AttentionAndSelectionAreDrawnWithTheCardBorders(t *testing.T) {
	w := legendWidget()
	lines := strings.Join(w.legendLines(), "\n")

	// A sample is a few lines tall and sits beside its description, so it is
	// found line by line.
	for _, style := range []string{
		w.styles.CardAttention.Render(legendSampleBox),
		w.styles.CardFocused.Render(legendSampleBox),
	} {
		for _, line := range strings.Split(style, "\n") {
			assert.Contains(t, lines, line)
		}
	}
}

func TestLegend_NamesEachSection(t *testing.T) {
	text := legendText(legendWidget())

	for _, want := range []string{"Card", "Reviewers", "Attention", "Header"} {
		assert.Contains(t, text, want)
	}
}

func TestLegend_WaitingAndReadyMarkersAreExplained(t *testing.T) {
	text := legendText(legendWidget())

	assert.Contains(t, text, glyphWaiting)
	assert.Contains(t, text, glyphReady)
	assert.Contains(t, text, "ready to merge")
}

func TestLegend_AgeColoursNameTheRealThresholds(t *testing.T) {
	w := legendWidget()

	text := legendText(w)

	assert.Contains(t, text, domain.FormatDuration(w.styles.LifetimeWarn))
	assert.Contains(t, text, domain.FormatDuration(w.styles.LifetimeError))
}

// --- on screen ---

func TestLegend_ShowsOnTheLegendTab(t *testing.T) {
	m := tap(t, helpOpen(t), "tab")

	screen := plainScreen(m)

	for _, want := range []string{"Reviewers", "Attention", "Header", glyphWaiting, "💬", "col×"} {
		assert.Contains(t, screen, want)
	}
}

func TestLegend_ScrollsWhenTheTerminalIsShort(t *testing.T) {
	m := helpOpen(t)
	m = resize(t, m, 120, 24)
	m = tap(t, m, "tab")
	lines := len(m.helpModal.legendLines())
	require.Greater(t, lines, m.helpModal.bodyRows(), "the legend must overflow a 24-row terminal")
	top := plainScreen(m)
	assert.Contains(t, top, "↓ more")

	for range len(m.helpModal.legendLines()) {
		m = tap(t, m, "down")
	}
	bottom := plainScreen(m)

	assert.NotEqual(t, top, bottom)
	assert.Contains(t, bottom, "↑ more")
	assert.NotContains(t, bottom, "↓ more")

	for range len(m.helpModal.legendLines()) {
		m = tap(t, m, "up")
	}

	assert.Equal(t, top, plainScreen(m))
}

func TestLegend_NoSectionTitleIsDuplicated(t *testing.T) {
	var titles []string
	for _, s := range legendWidget().legendSections() {
		titles = append(titles, s.title)
	}

	assert.Len(t, slices.Compact(slices.Sorted(slices.Values(titles))), len(titles))
}
