package tui

import (
	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
)

// Content width bounds of the yes/no dialog: wide enough that a bare question
// does not look cramped, narrow enough that a long MR title wraps.
const (
	confirmMinWidth = 34
	confirmMaxWidth = 52
	confirmCancel   = "Cancel"
	confirmGap      = "   "
)

// dismissOverlayMsg asks the root model to close the active exclusive
// overlay. An overlay widget emits it instead of reaching into the router,
// so it never needs a reference back to the model that opened it.
type dismissOverlayMsg struct{}

func dismissOverlayCmd() tea.Msg { return dismissOverlayMsg{} }

// confirmPrompt is the wording of a yes/no dialog: the question, an optional
// detail under it, optional pre-drawn lines under that, and the verb on the
// button that goes ahead.
type confirmPrompt struct {
	Title string
	Body  string
	// Detail is drawn left-aligned under the body, one string per line. It carries
	// content too long to centre, such as a list of changes.
	Detail []string
	// Width is the content width; zero sizes the dialog to its title, body and
	// buttons within the usual bounds.
	Width  int
	Accept string
}

// confirmAnswer is what a keypress decided about a yes/no dialog.
type confirmAnswer int

const (
	confirmPending  confirmAnswer = iota // still asking
	confirmAccepted                      // go ahead
	confirmDeclined                      // close without acting
)

// confirmWidget is a yes/no dialog with two buttons. Confirming emits the
// caller's message alongside the dismissal, so the caller decides what
// confirmation means without this widget knowing anything about it.
type confirmWidget struct {
	styles        Styles
	keys          ConfirmKeyMap
	prompt        confirmPrompt
	cancelFocused bool // the accept button has focus when the dialog opens
	onConfirm     func() tea.Msg
}

func newConfirmWidget(
	prompt confirmPrompt, styles Styles, keys ConfirmKeyMap, onConfirm func() tea.Msg,
) *confirmWidget {
	return &confirmWidget{styles: styles, keys: keys, prompt: prompt, onConfirm: onConfirm}
}

func (w *confirmWidget) Init() tea.Cmd { return nil }

// answer applies a keypress to the dialog, moving the button focus if that is
// what the key does, and reports what it decided.
func (w *confirmWidget) answer(msg tea.KeyPressMsg) confirmAnswer {
	switch {
	case w.keys.Switch.Match(msg):
		w.cancelFocused = !w.cancelFocused
	case w.keys.Select.Match(msg):
		if w.cancelFocused {
			return confirmDeclined
		}
		return confirmAccepted
	case w.keys.Confirm.Match(msg):
		return confirmAccepted
	case w.keys.Cancel.Match(msg):
		return confirmDeclined
	}
	return confirmPending
}

func (w *confirmWidget) Update(msg tea.Msg) (tea.Model, tea.Cmd) { //nolint:ireturn
	kMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return w, nil
	}
	switch w.answer(kMsg) {
	case confirmAccepted:
		return w, tea.Batch(dismissOverlayCmd, w.onConfirm)
	case confirmDeclined:
		return w, dismissOverlayCmd
	case confirmPending:
	}
	return w, nil
}

func (w *confirmWidget) render() string {
	buttons := w.renderButtons()
	width := max(lip.Width(w.prompt.Title), lip.Width(w.prompt.Body), lip.Width(buttons), confirmMinWidth)
	width = min(width, confirmMaxWidth)
	if w.prompt.Width > 0 {
		width = w.prompt.Width
	}

	parts := []string{w.styles.ConfirmTitle.Width(width).Render(w.prompt.Title)}
	if w.prompt.Body != "" {
		parts = append(parts, "", w.styles.ConfirmBody.Width(width).Render(w.prompt.Body))
	}
	if len(w.prompt.Detail) > 0 {
		parts = append(parts, "")
		parts = append(parts, w.prompt.Detail...)
	}
	parts = append(parts, "", lip.PlaceHorizontal(width, lip.Center, buttons))
	return w.styles.ConfirmBorder.Render(lip.JoinVertical(lip.Left, parts...))
}

// renderButtons draws the two buttons at the same width, the focused one filled
// with the accent color.
func (w *confirmWidget) renderButtons() string {
	labelW := max(lip.Width(w.prompt.Accept), lip.Width(confirmCancel))
	button := func(label string, focused bool) string {
		style := w.styles.ConfirmButton
		if focused {
			style = w.styles.ConfirmButtonFocused
		}
		return style.Width(labelW + style.GetHorizontalPadding()).Render(label)
	}
	return lip.JoinHorizontal(lip.Top,
		button(w.prompt.Accept, !w.cancelFocused), confirmGap, button(confirmCancel, w.cancelFocused))
}

func (w *confirmWidget) View() tea.View { return tea.NewView(w.render()) }
