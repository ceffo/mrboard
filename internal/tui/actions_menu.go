package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
)

// runActionMsg asks the root model to run an action as if its key had been
// pressed on the screen the user came from. It is the one way a panel that
// lists actions (the actions menu, and the help's Keys tab) runs one, so every
// action keeps a single implementation: the handler its own key reaches.
type runActionMsg struct {
	// key is the raw key name the action is bound to.
	key string
}

func runActionCmd(rawKey string) tea.Cmd {
	return func() tea.Msg { return runActionMsg{key: rawKey} }
}

// closeActionsMenuMsg asks the root model to close the actions menu.
type closeActionsMenuMsg struct{}

func closeActionsMenuCmd() tea.Msg { return closeActionsMenuMsg{} }

// actionsMenu is the popup opened by 'space': every action that applies to the
// selected MR, grouped by intent, each with its direct key. Unavailable
// actions are listed dimmed with their reason. It owns its cursor and renders
// itself; whether it is open, and what running a row means, belong to the root
// model.
type actionsMenu struct {
	styles Styles
	keys   ActionsMenuKeyMap
	title  string
	rows   []menuRow
	cursor int
}

func newActionsMenu(styles Styles, keys ActionsMenuKeyMap, title string, rows []menuRow) *actionsMenu {
	return &actionsMenu{styles: styles, keys: keys, title: title, rows: rows}
}

func (w *actionsMenu) Init() tea.Cmd { return nil }

// Update moves the cursor, closes the menu, and runs a row: the highlighted
// one on enter, or the one whose direct key was pressed. Running a row only
// reports it; the root model closes the menu and dispatches the action.
func (w *actionsMenu) Update(msg tea.Msg) (tea.Model, tea.Cmd) { //nolint:ireturn
	kMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return w, nil
	}
	switch {
	case w.keys.Close.Match(kMsg):
		return w, closeActionsMenuCmd
	case w.keys.Up.Match(kMsg):
		w.cursor = max(w.cursor-1, 0)
	case w.keys.Down.Match(kMsg):
		w.cursor = min(w.cursor+1, len(w.rows)-1)
	case w.keys.Run.Match(kMsg):
		if w.cursor < len(w.rows) {
			return w, runActionCmd(w.rows[w.cursor].rawKey)
		}
	default:
		// A row's own key runs it, available or not: an unavailable action's
		// key is answered by the root model's reason toast.
		if i := slices.IndexFunc(w.rows, func(r menuRow) bool { return r.rawKey == kMsg.String() }); i >= 0 {
			return w, runActionCmd(w.rows[i].rawKey)
		}
	}
	return w, nil
}

func (w *actionsMenu) View() tea.View { return tea.NewView(w.render()) }

// render draws the popup: one aligned row per action, the group named on the
// first row of its run, the highlighted row marked, and the menu's own keys as
// the hint line.
func (w *actionsMenu) render() string {
	groupW, keyW := 0, 0
	for _, r := range w.rows {
		groupW = max(groupW, utf8.RuneCountInString(r.group.String()))
		keyW = max(keyW, lip.Width(r.key))
	}

	var b strings.Builder
	b.WriteString(w.styles.PopupTitle.Render(w.title))
	b.WriteString("\n\n")
	prev := MenuNone
	for i, r := range w.rows {
		group := ""
		if r.group != prev {
			group, prev = r.group.String(), r.group
		}
		b.WriteString(w.renderRow(r, group, groupW, keyW, i == w.cursor))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(w.styles.PopupHint.Render(renderHints(ActionsMenuCtx)))
	return w.styles.PopupBorder.Render(b.String())
}

func (w *actionsMenu) renderRow(r menuRow, group string, groupW, keyW int, selected bool) string {
	marker := "  "
	if selected {
		marker = "▸ "
	}
	groupCell := fmt.Sprintf("%-*s", groupW, group)
	keyCell := r.key + strings.Repeat(" ", keyW-lip.Width(r.key))
	label := r.label
	if r.unavailable != "" {
		label += " · " + r.unavailable
	}
	switch {
	case selected:
		return w.styles.PopupItemFocused.Render(marker + groupCell + "  " + keyCell + "  " + label)
	case r.unavailable != "":
		return w.styles.HelpUnavailable.Render(marker + groupCell + "  " + keyCell + "  " + label)
	default:
		return marker + w.styles.HelpSection.Render(groupCell) + "  " +
			w.styles.HelpKey.Render(keyCell) + "  " + w.styles.HelpLabel.Render(label)
	}
}

// namedKeyPresses are the key presses for the multi-character key names the
// keymap uses; every other raw key is one character, or ctrl+ one.
var namedKeyPresses = map[string]tea.KeyPressMsg{
	"enter":     {Code: tea.KeyEnter},
	"esc":       {Code: tea.KeyEscape},
	"tab":       {Code: tea.KeyTab},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift},
	"space":     {Code: tea.KeySpace, Text: " "},
	"up":        {Code: tea.KeyUp},
	"down":      {Code: tea.KeyDown},
	"left":      {Code: tea.KeyLeft},
	"right":     {Code: tea.KeyRight},
	"delete":    {Code: tea.KeyDelete},
}

// keyPressFor builds the key press whose String() is the raw key name, the
// form Action.Match compares against. It lets the root model dispatch an
// action by its key without a terminal event behind it.
func keyPressFor(raw string) tea.KeyPressMsg {
	if msg, ok := namedKeyPresses[raw]; ok {
		return msg
	}
	if rest, ok := strings.CutPrefix(raw, "ctrl+"); ok {
		if r, size := utf8.DecodeRuneInString(rest); size == len(rest) {
			return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}
		}
	}
	r, _ := utf8.DecodeRuneInString(raw)
	return tea.KeyPressMsg{Code: r, Text: raw}
}
