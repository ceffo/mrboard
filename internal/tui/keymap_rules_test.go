package tui

import (
	"fmt"
	"slices"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
)

// The key grammar (docs/adr/0019-key-grammar-and-actions-menu.md) is checked
// against the registry, not against a list of keys: each rule is a function
// over contexts, so a rule breaks the build for any context a contributor adds,
// and a test can feed a rule a context that breaks it.

// escViolations lists the non-root contexts that bind no esc: a panel with no
// way back is a trap.
func escViolations(ctxs []*Context) []string {
	var out []string
	for _, ctx := range ctxs {
		if ctx.Root() || ctx.binds("esc") {
			continue
		}
		out = append(out, ctx.Name())
	}
	return out
}

// openerViolations lists the contexts opened by an action whose own key, pressed
// again, does not close them. A context that captures text is exempt: its
// opener may be a character the user is typing.
func openerViolations(ctxs []*Context) []string {
	var out []string
	for _, ctx := range ctxs {
		opener := ctx.OpenedBy()
		if opener == nil || ctx.CapturesText() {
			continue
		}
		if !slices.ContainsFunc(opener.Keys(), ctx.binds) {
			out = append(out, fmt.Sprintf("%s (opened by %q)", ctx.Name(), opener.Help().Key))
		}
	}
	return out
}

// shiftLetter reports whether raw is one uppercase letter: a key the user types
// with Shift held.
func shiftLetter(raw string) bool {
	r, size := utf8.DecodeRuneInString(raw)
	return size == len(raw) && unicode.IsUpper(r)
}

// grammarViolations lists every Shift-letter key that does not narrow or switch
// what the board shows (CategoryView) and is not in the reviewed allow-list. An
// allow-list key is "<context>/<key>". It also returns the allow-list entries no
// key needs any more, so the list cannot rot.
func grammarViolations(ctxs []*Context, allow map[string]string) (violations, stale []string) {
	used := map[string]bool{}
	for _, ctx := range ctxs {
		for _, a := range ctx.actions {
			for _, k := range a.Keys() {
				if !shiftLetter(k) || a.Category == CategoryView {
					continue
				}
				id := ctx.Name() + "/" + k
				if _, ok := allow[id]; ok {
					used[id] = true
					continue
				}
				violations = append(violations, fmt.Sprintf("%s (%s)", id, a.Help().Desc))
			}
		}
	}
	for id := range allow {
		if !used[id] {
			stale = append(stale, id)
		}
	}
	slices.Sort(stale)
	return violations, stale
}

// shiftExceptions is the reviewed list of Shift-letter keys that do not narrow
// or switch the board. Adding a line here is a design decision: say why.
var shiftExceptions = map[string]string{
	"board/O":           "open ticket: shares a key with o, open MR (ADR-0019)",
	"load/L":            "toggles the view L switched to; a Shift key undoes itself",
	"diff/G":            "jump to the bottom, paired with g for the top",
	"reviewer-editor/T": "set team: a single-purpose key inside the editor",
}

func TestRegistry_EveryNonRootContextBindsEsc(t *testing.T) {
	assert.Empty(t, escViolations(AllContexts()))
}

func TestRegistry_EscRuleFailsForAContextWithoutIt(t *testing.T) {
	trap := NewDynamicContext("trap", "Trap", []*Action{
		new(Act("x", "do x", PriorityCore, CategoryAct)),
	})
	root := NewDynamicContext("root", "Root", []*Action{
		new(Act("x", "do x", PriorityCore, CategoryAct)),
	}, WithRoot())

	assert.Equal(t, []string{"trap"}, escViolations([]*Context{trap, root}))
}

func TestRegistry_AnOpenedContextClosesOnItsOpenerKey(t *testing.T) {
	assert.Empty(t, openerViolations(AllContexts()))
}

func TestRegistry_OpenedPanelsAreLinkedToTheirOpeners(t *testing.T) {
	linked := map[string]string{}
	for _, ctx := range AllContexts() {
		if opener := ctx.OpenedBy(); opener != nil {
			linked[ctx.Name()] = opener.Help().Key
		}
	}

	assert.Equal(t, map[string]string{
		"detail":            "↵",
		ctxLoad:             "L",
		labelDiff:           "d",
		ctxSettings:         ",",
		"reviewer-editor":   "a",
		"reviewer-siblings": keyTab,
		"reviewer-search":   "/",
		"actions-menu":      keySpace,
		labelHelp:           "?",
		"help-legend":       "?",
		"help-news":         "?",
	}, linked)
}

func TestRegistry_OpenerRuleFailsForAPanelThatIgnoresItsOpenerKey(t *testing.T) {
	opener := Act("p", "open panel", PriorityCore, CategoryAct)
	ignores := NewDynamicContext("ignores", "Ignores", []*Action{
		new(Act("esc", "close", PriorityCore, CategoryGeneral)),
	}, WithOpenedBy(&opener))
	closes := NewDynamicContext("closes", "Closes", []*Action{
		new(Act("p/esc", "close", PriorityCore, CategoryGeneral, "p", "esc")),
	}, WithOpenedBy(&opener))
	typing := NewDynamicContext("typing", "Typing", []*Action{
		new(Act("esc", "cancel", PriorityCore, CategoryGeneral)),
	}, WithOpenedBy(&opener), WithCapturesText())

	got := openerViolations([]*Context{ignores, closes, typing})

	assert.Equal(t, []string{`ignores (opened by "p")`}, got, "a text-capturing panel is exempt")
}

func TestRegistry_ShiftKeysNarrowOrSwitchUnlessReviewed(t *testing.T) {
	violations, stale := grammarViolations(AllContexts(), shiftExceptions)

	assert.Empty(t, violations)
	assert.Empty(t, stale, "an exception no key needs any more must be deleted")
}

func TestRegistry_GrammarRuleFailsForAShiftKeyThatActs(t *testing.T) {
	acts := NewDynamicContext("acts", "Acts", []*Action{
		new(Act("X", "delete everything", PriorityCore, CategoryAct)),
		new(Act("Y", "show less", PriorityCore, CategoryView)),
	})

	violations, stale := grammarViolations([]*Context{acts}, map[string]string{"acts/Z": "gone"})

	assert.Equal(t, []string{"acts/X (delete everything)"}, violations)
	assert.Equal(t, []string{"acts/Z"}, stale)
}

// TestRegistry_ScopeClearingKeysAreShiftOrTab pins the other half of the
// grammar: the key that clears a header scope is a Shift key (or the view
// switch), never a lowercase act.
func TestRegistry_ScopeClearingKeysAreShiftOrTab(t *testing.T) {
	for scope, label := range headerClearKeys() {
		assert.True(t, shiftLetter(label) || label == keyTab, "scope %d is cleared by %q", scope, label)
	}
}

// outwardWriterStates builds, per action label, a Model in which pressing that
// action's key would write outside mrboard if it ran at once.
var outwardWriterStates = map[string]func(t *testing.T) Model{
	labelNotify: func(t *testing.T) Model {
		m, _ := boardModel(t)
		return m
	},
	"update": func(t *testing.T) Model {
		m, _ := boardModel(t)
		m.keys.Update.Enable()
		return m
	},
	labelUndraft: func(t *testing.T) Model {
		m, _ := modelWithMR(t, &config.Config{}, draftMR())
		return m
	},
}

func outwardWriters() []Action {
	var out []Action
	for _, ctx := range AllContexts() {
		for _, a := range ctx.actions {
			if a.Outward {
				out = append(out, *a)
			}
		}
	}
	return out
}

func TestRegistry_EveryOutwardWritingActionAsksFirst(t *testing.T) {
	writers := outwardWriters()
	require.NotEmpty(t, writers)

	for _, a := range writers {
		t.Run(a.Help().Desc, func(t *testing.T) {
			state, ok := outwardWriterStates[a.Help().Desc]
			require.True(t, ok, "an action that writes outside mrboard needs a state here proving it confirms")

			m := state(t)
			next, cmd := m.handleKey(keyPressFor(a.Keys()[0]))
			m = next.(Model)

			require.NotNil(t, m.confirm, "the action must open a confirm dialog")
			assert.Equal(t, overlayKindConfirm, m.overlay.active())
			assert.Nil(t, cmd, "nothing runs before the user answers")
		})
	}
}

func TestRegistry_OutwardWritersAreTheOnesTheADRNames(t *testing.T) {
	var labels []string
	for _, a := range outwardWriters() {
		labels = append(labels, a.Help().Desc)
	}
	slices.Sort(labels)

	assert.Equal(t, []string{labelNotify, labelUndraft, "update"}, labels)
}

func TestRegistry_UndraftIsReachableFromTheMenuOnly(t *testing.T) {
	m, _ := modelWithMR(t, &config.Config{}, draftMR())
	var row menuRow
	for _, r := range menuRows(m.baseStack()) {
		if r.label == labelUndraft {
			row = r
		}
	}
	require.NotEmpty(t, row.label, "undraft is a row of the actions menu")
	assert.Empty(t, row.key, "a menu-only row advertises no direct key")

	for _, k := range []string{"U", "u"} {
		next, _ := m.handleKey(keyPress(k))
		assert.Nil(t, next.(Model).confirm, "key %q must not undraft", k)
	}
	assert.Equal(t, domain.PhaseDraft, m.focusedMR().Phase)
}
