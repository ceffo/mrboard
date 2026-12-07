package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/ceffo/mrboard/internal/domain"
)

// notifyRequestedMsg is emitted when the user confirms notifying about an MR.
type notifyRequestedMsg struct{ MR domain.MergeRequest }

// newNotifyConfirmDialog builds the yes/no dialog offered when the user presses
// the notify key on a focused MR: a notification posts to a shared channel and
// cannot be taken back, so nothing is sent until the user confirms.
func newNotifyConfirmDialog(mr domain.MergeRequest, styles Styles, keys ConfirmKeyMap) *confirmWidget {
	prompt := confirmPrompt{
		Title:  "Notify the channel?",
		Body:   fmt.Sprintf("!%d — %s", mr.IID, mr.Title),
		Accept: "Notify",
	}
	return newConfirmWidget(prompt, styles, keys, func() tea.Msg {
		return notifyRequestedMsg{MR: mr}
	})
}
