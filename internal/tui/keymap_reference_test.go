package tui

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keybindingReferencePath is the committed reference, relative to this package.
const keybindingReferencePath = "../../docs/keybindings-reference.md"

// updateReference rewrites the committed reference instead of comparing to it.
// `just keybindings-docs` passes it.
var updateReference = flag.Bool("update-keybinding-reference", false,
	"rewrite docs/keybindings-reference.md from the keymap registry")

func TestKeybindingReferenceListsEveryActionPerContext(t *testing.T) {
	a := Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k")
	b := Act("o", "open MR", PriorityCommon, CategoryAct)
	c := Act("esc", "cancel", PriorityCore, CategoryGeneral)
	board := NewDynamicContext("board-x", "Board X", []*Action{&a, &b})
	search := NewDynamicContext("search-x", "Search X", []*Action{&c}, WithCapturesText())

	got := keybindingReference([]*Context{board, search})

	assert.Contains(t, got, "## Board X (`board-x`)")
	assert.Contains(t, got, "| `↑/k` | up | Navigate |")
	assert.Contains(t, got, "| `o` | open MR | Act |")
	assert.Contains(t, got, "## Search X (`search-x`)")
	assert.Contains(t, got, "| `esc` | cancel | General |")
	assert.Less(t, strings.Index(got, "## Board X"), strings.Index(got, "## Search X"),
		"contexts keep registry order")
}

func TestKeybindingReferenceIncludesActionsThatAreCurrentlyDisabled(t *testing.T) {
	a := Act("S", "sprint filter", PriorityModal, CategoryView)
	a.SetEnabled(false)
	ctx := NewDynamicContext("board-y", "Board Y", []*Action{&a})

	got := keybindingReference([]*Context{ctx})

	assert.Contains(t, got, "| `S` | sprint filter | View |",
		"the reference documents what exists, not what the current config enables")
}

func TestKeybindingReferenceFlagsContextsThatOwnKeyInput(t *testing.T) {
	a := Act("↵", "add", PriorityCore, CategoryGeneral, "enter")
	typing := NewDynamicContext("typing", "Typing", []*Action{&a}, WithCapturesText())
	dialog := NewDynamicContext("dialog", "Dialog", []*Action{&a}, WithModal())
	plain := NewDynamicContext("plain", "Plain", []*Action{&a})

	assert.Contains(t, keybindingReference([]*Context{typing}), "Captures text input")
	assert.Contains(t, keybindingReference([]*Context{dialog}), "Modal dialog")
	plainOut := keybindingReference([]*Context{plain})
	assert.NotContains(t, plainOut, "Captures text input")
	assert.NotContains(t, plainOut, "Modal dialog")
}

func TestKeybindingReferenceEscapesTablePipes(t *testing.T) {
	a := Act("|", "pipe", PriorityModal, CategoryAct)
	ctx := NewDynamicContext("pipes", "Pipes", []*Action{&a})

	assert.Contains(t, keybindingReference([]*Context{ctx}), "| `\\|` | pipe | Act |")
}

func TestKeybindingReferenceCoversEveryRegisteredContext(t *testing.T) {
	got := keybindingReference(AllContexts())

	require.NotEmpty(t, AllContexts())
	for _, ctx := range AllContexts() {
		assert.Contains(t, got, "## "+ctx.Title()+" (`"+ctx.Name()+"`)")
	}
}

// TestKeybindingReferenceIsUpToDate fails when docs/keybindings-reference.md
// differs from what the registry generates, so the docs cannot drift from the
// keymap.
func TestKeybindingReferenceIsUpToDate(t *testing.T) {
	want := keybindingReference(AllContexts())

	if *updateReference {
		require.NoError(t, os.WriteFile(keybindingReferencePath, []byte(want), 0o644))
		return
	}

	got, err := os.ReadFile(keybindingReferencePath)
	require.NoError(t, err, "docs/keybindings-reference.md is missing: run `just keybindings-docs`")
	assert.Equal(t, want, string(got),
		"docs/keybindings-reference.md is stale: run `just keybindings-docs` and commit the result")
}
