package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

func newTestConfirm() *confirmWidget {
	return newConfirmWidget(confirmPrompt{Title: "t", Accept: "ok"},
		NewStyles(LoadThemeByName("default"), true), DefaultConfirmKeyMap,
		func() tea.Msg { return nil })
}

func TestConfirm_HorizontalKeysMoveTheButtonFocus(t *testing.T) {
	for _, key := range []string{"left", "right", "h", "l", keyTab, "shift+tab"} {
		w := newTestConfirm()

		assert.Equal(t, confirmPending, w.answer(keyPressFor(key)), key)
		assert.True(t, w.cancelFocused, "%s moves focus to Cancel", key)
	}
}

func TestConfirm_EnterFollowsTheFocusedButtonAfterHL(t *testing.T) {
	w := newTestConfirm()
	w.answer(keyPressFor("l"))
	assert.Equal(t, confirmDeclined, w.answer(keyPressFor("enter")))

	w.answer(keyPressFor("h"))
	assert.Equal(t, confirmAccepted, w.answer(keyPressFor("enter")))
}
