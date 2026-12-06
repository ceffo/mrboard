package tui

import (
	tea "charm.land/bubbletea/v2"
)

// newQuitConfirmDialog builds the yes/no dialog offered when the user presses
// the quit key. The model routes its two keys itself instead of through
// confirmWidget.Update, because dismissing it must leave the overlay slot, and
// the layer in it, untouched.
func newQuitConfirmDialog(styles Styles, keys ConfirmKeyMap) *confirmWidget {
	return newConfirmWidget("Quit", "Quit mrboard?", styles, keys, func() tea.Msg { return tea.QuitMsg{} })
}
