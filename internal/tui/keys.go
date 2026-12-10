package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/ceffo/mrboard/internal/config"
)

// This file is the single source of truth for every keybinding in mrboard:
// each action is defined exactly once as an Action and registered into a
// Context. Widgets dispatch against these same values; the footer and the
// '?' help modal render them. key.NewBinding must not appear anywhere else
// (enforced by TestBindingsDefinedOnlyInKeys).
//
// Actions shared between contexts (e.g. "open MR" on board, detail and diff
// view) are declared once below and assigned into each keymap.

// Shared actions — defined once, referenced by several contexts.
var (
	actOpenMR = Act("o", "open MR", PriorityModal, CategoryAct).InMenu(MenuOpen)
	actDiff   = Act("d", "diff", PriorityModal, CategoryAct).InMenu(MenuOpen)
	actCopy   = Act("c", "copy URL", PriorityModal, CategoryAct).InMenu(MenuOpen)

	actTicketOnly = Act("I", "filter by Jira ID", PriorityModal, CategoryView).InMenu(MenuFilter)
	actAuthorOnly = Act("A", "filter by author", PriorityModal, CategoryView).InMenu(MenuFilter)

	// actActions opens the actions menu on the selected MR; the board, the
	// details panel and the review load view each bind it.
	actActions = Act("space", "actions", PriorityCore, CategoryAct)
)

// actToggleView is shared by the board and the load view; each keymap holds
// its own copy, so enablement is set on both.
func actToggleView() Action { return Act("tab", "toggle view", PriorityCommon, CategoryView) }

// actRefresh is shared by the board and the load view.
func actRefresh() Action { return Act("r", "refresh", PriorityCommon, CategoryAct) }

// BaseKeyMap is always active at the bottom of the context stack. Its keys
// are shadowed by any context that binds them and suppressed entirely while
// a text input captures keys (except ctrl+c, which always quits).
type BaseKeyMap struct {
	Help Action
	Quit Action
}

// DefaultBaseKeyMap is the default always-on binding set.
var DefaultBaseKeyMap = BaseKeyMap{
	Help: Act("?", "help", PriorityPinned, CategoryGeneral),
	Quit: Act("q", "quit", PriorityPinned, CategoryGeneral, "q", "ctrl+c"),
}

// BaseCtx is the always-on bottom of the context stack.
var BaseCtx = NewContext("base", "mrboard", &DefaultBaseKeyMap, WithRoot())

// Help actions shared by the help's tabs.
var (
	actHelpClose   = Act("? · esc", "close", PriorityPinned, CategoryGeneral, "?", "esc")
	actHelpNextTab = Act("tab", "next tab", PriorityCore, CategoryView)
	actHelpPrevTab = Act("shift+tab", "prev tab", PriorityModal, CategoryView)
	actHelpUp      = Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k")
	actHelpDown    = Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j")
)

// HelpKeyMap holds the keybindings of the help's Keys tab while browsing it.
// The tab is a reference laid out in columns, so it turns whole pages.
type HelpKeyMap struct {
	PrevPage Action
	NextPage Action
	Filter   Action
	NextTab  Action
	PrevTab  Action
	Close    Action
}

// DefaultHelpKeyMap is the default binding set for the help's Keys tab.
var DefaultHelpKeyMap = HelpKeyMap{
	PrevPage: Act("↑/k/pgup", "prev page", PriorityCore, CategoryNavigate, "up", "k", "pgup"),
	NextPage: Act("↓/j/pgdn", "next page", PriorityCore, CategoryNavigate, "down", "j", "pgdown"),
	Filter:   Act("/", "filter", PriorityCommon, CategoryView),
	NextTab:  actHelpNextTab,
	PrevTab:  actHelpPrevTab,
	Close:    actHelpClose,
}

// HelpCtx sits on top of the stack while the help's Keys tab is open; it owns
// all key input, so only its own bindings are reachable.
var HelpCtx = NewContext("help", "Help", &DefaultHelpKeyMap,
	WithModal(),
	WithOpenedBy(&DefaultBaseKeyMap.Help),
	WithFooterGroup("↑↓", "page", &DefaultHelpKeyMap.PrevPage, &DefaultHelpKeyMap.NextPage),
)

// HelpLegendKeyMap holds the keybindings of the help's Legend tab, which only
// scrolls.
type HelpLegendKeyMap struct {
	Up      Action
	Down    Action
	NextTab Action
	PrevTab Action
	Close   Action
}

// DefaultHelpLegendKeyMap is the default binding set for the help's Legend tab.
var DefaultHelpLegendKeyMap = HelpLegendKeyMap{
	Up:      actHelpUp,
	Down:    actHelpDown,
	NextTab: actHelpNextTab,
	PrevTab: actHelpPrevTab,
	Close:   actHelpClose,
}

// HelpLegendCtx sits on top of the stack while the help's Legend tab is open.
var HelpLegendCtx = NewContext("help-legend", "Help", &DefaultHelpLegendKeyMap,
	WithModal(),
	WithOpenedBy(&DefaultBaseKeyMap.Help),
	WithFooterGroup("↑↓", "scroll", &DefaultHelpLegendKeyMap.Up, &DefaultHelpLegendKeyMap.Down),
)

// HelpNewsKeyMap holds the keybindings of the help's What's new tab. Like the
// Legend it only scrolls, so it shares that tab's bindings.
type HelpNewsKeyMap = HelpLegendKeyMap

// DefaultHelpNewsKeyMap is the default binding set for the help's What's new tab.
var DefaultHelpNewsKeyMap = HelpNewsKeyMap{
	Up:      actHelpUp,
	Down:    actHelpDown,
	NextTab: actHelpNextTab,
	PrevTab: actHelpPrevTab,
	Close:   actHelpClose,
}

// HelpNewsCtx sits on top of the stack while the help's What's new tab is open.
var HelpNewsCtx = NewContext("help-news", "Help", &DefaultHelpNewsKeyMap,
	WithModal(),
	WithOpenedBy(&DefaultBaseKeyMap.Help),
	WithFooterGroup("↑↓", "scroll", &DefaultHelpNewsKeyMap.Up, &DefaultHelpNewsKeyMap.Down),
)

// HelpFilterKeyMap holds the keybindings of the Keys tab's filter input.
// Paging is arrow-only: j/k and every other printable key, ? included, type
// into the filter.
type HelpFilterKeyMap struct {
	PrevPage Action
	NextPage Action
	Clear    Action
}

// DefaultHelpFilterKeyMap is the default binding set for the help's filter.
var DefaultHelpFilterKeyMap = HelpFilterKeyMap{
	PrevPage: Act("↑/pgup", "prev page", PriorityCore, CategoryNavigate, "up", "pgup"),
	NextPage: Act("↓/pgdn", "next page", PriorityCore, CategoryNavigate, "down", "pgdown"),
	Clear:    Act("esc", "clear filter", PriorityCore, CategoryGeneral),
}

// HelpFilterCtx sits on top of the stack while the Keys tab's filter is being
// typed; it captures text.
var HelpFilterCtx = NewContext("help-filter", "Help filter", &DefaultHelpFilterKeyMap,
	WithCapturesText(),
	WithFooterGroup("↑↓", "page", &DefaultHelpFilterKeyMap.PrevPage, &DefaultHelpFilterKeyMap.NextPage),
)

// BoardKeyMap contains all keybindings for board mode.
//
// The footer shows the keys that open another screen (details, point of view,
// review load, settings) plus refresh and `space actions`; the keys that act
// on the selected MR are in the actions menu. Fields are declared in the order
// the footer shows them, since actions of one priority keep declaration order.
type BoardKeyMap struct {
	Up         Action
	Down       Action
	Left       Action
	Right      Action
	Detail     Action
	Actions    Action
	ToggleView Action
	Load       Action
	Settings   Action
	Refresh    Action
	Open       Action
	CopyURL    Action
	Reviewers  Action
	Diff       Action
	Sort       Action
	Sprint     Action
	Notify     Action
	OpenTicket Action
	Filter     Action
	TicketOnly Action
	AuthorOnly Action
	Update     Action
	Undraft    Action
}

// DefaultBoardKeyMap is the default keybinding set for board mode.
var DefaultBoardKeyMap = BoardKeyMap{
	Up:         Act("↑/k", "up", PriorityModal, CategoryNavigate, "up", "k"),
	Down:       Act("↓/j", "down", PriorityModal, CategoryNavigate, "down", "j"),
	Left:       Act("←/h", "left", PriorityModal, CategoryNavigate, "left", "h"),
	Right:      Act("→/l", "right", PriorityModal, CategoryNavigate, "right", "l"),
	Detail:     Act("↵", "details", PriorityCore, CategoryNavigate, "enter"),
	Actions:    actActions,
	ToggleView: actToggleView(),
	Load:       Act("L", "review load", PriorityCommon, CategoryView),
	Settings:   Act(",", "settings", PriorityCommon, CategoryGeneral),
	Refresh:    actRefresh(),
	Open:       actOpenMR,
	CopyURL:    actCopy,
	Reviewers:  Act("a", "reviewers", PriorityModal, CategoryAct).InMenu(MenuReview),
	Diff:       actDiff,
	Sort:       Act("s", "sort", PriorityModal, CategoryView),
	Sprint:     Act("S", "sprint filter", PriorityModal, CategoryView),
	Notify:     Act("n", "notify", PriorityModal, CategoryAct).InMenu(MenuReview).WritesOutside(),
	OpenTicket: Act("O", "open jira", PriorityModal, CategoryAct).InMenu(MenuOpen),
	Filter:     Act("f", "filter", PriorityModal, CategoryView),
	TicketOnly: actTicketOnly,
	AuthorOnly: actAuthorOnly,
	Update:     Act("u", "update", PriorityModal, CategoryAct).WritesOutside(),
	// Undraft writes to GitLab and is rare, so it has no direct key: the actions
	// menu is its only way in, and its confirmation guards the write.
	Undraft: ActMenuOnly("undraft", MenuReview, CategoryAct).WritesOutside(),
}

// BoardCtx is the board-mode context, the bottom screen.
var BoardCtx = NewContext("board", "Board", &DefaultBoardKeyMap, WithRoot())

// LoadKeyMap holds keybindings for the review load view (docs/adr/0015, "TUI
// display mode"). Selection moves over MR lines; detail, open, copy and diff
// act on the selected MR as they do on the board's focused card.
type LoadKeyMap struct {
	Up         Action
	Down       Action
	Detail     Action
	Group      Action
	Sort       Action
	Remaining  Action
	Open       Action
	CopyURL    Action
	Diff       Action
	Refresh    Action
	ToggleView Action
	TicketOnly Action
	AuthorOnly Action
	Actions    Action
	Close      Action
}

// DefaultLoadKeyMap is the default keybinding set for the load view.
var DefaultLoadKeyMap = LoadKeyMap{
	Up:         Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
	Down:       Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j"),
	Detail:     Act("↵", "details", PriorityCore, CategoryNavigate, "enter"),
	Group:      Act("g", "group", PriorityCore, CategoryView),
	Sort:       Act("s", "sort", PriorityCore, CategoryView),
	Remaining:  Act("R", "remaining only", PriorityCommon, CategoryView),
	Open:       actOpenMR,
	CopyURL:    actCopy,
	Diff:       actDiff,
	Refresh:    actRefresh(),
	ToggleView: actToggleView(),
	TicketOnly: actTicketOnly,
	AuthorOnly: actAuthorOnly,
	Actions:    actActions,
	Close:      Act("L/esc", "board", PriorityCore, CategoryGeneral, "L", "esc"),
}

// LoadCtx is the review load view context.
var LoadCtx = NewContext("load", "Review load", &DefaultLoadKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Load),
	WithFooterGroup("↑↓", "move", &DefaultLoadKeyMap.Up, &DefaultLoadKeyMap.Down),
)

// DetailKeyMap contains keybindings while the detail panel owns focus.
// Left/right are intentionally absent — reserved for future section navigation.
type DetailKeyMap struct {
	ScrollUp   Action
	ScrollDown Action
	Close      Action
	Open       Action
	CopyURL    Action
	Diff       Action
	TicketOnly Action
	AuthorOnly Action
	Actions    Action
}

// DefaultDetailKeyMap is the default keybinding set for the detail panel.
var DefaultDetailKeyMap = DetailKeyMap{
	ScrollUp:   Act("↑/k", "scroll up", PriorityCore, CategoryNavigate, "up", "k"),
	ScrollDown: Act("↓/j", "scroll down", PriorityCore, CategoryNavigate, "down", "j"),
	Close:      Act("esc/↵", "close", PriorityCore, CategoryGeneral, "esc", "enter"),
	Open:       actOpenMR,
	CopyURL:    actCopy,
	Diff:       actDiff,
	TicketOnly: actTicketOnly,
	AuthorOnly: actAuthorOnly,
	Actions:    actActions,
}

// DetailCtx is the detail-panel context.
var DetailCtx = NewContext("detail", "Details", &DefaultDetailKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Detail),
	WithFooterGroup("↑↓", "scroll", &DefaultDetailKeyMap.ScrollUp, &DefaultDetailKeyMap.ScrollDown),
)

// DiffViewKeyMap holds keybindings for the diff view.
type DiffViewKeyMap struct {
	PrevFile     Action
	NextFile     Action
	ScrollUp     Action
	ScrollDown   Action
	HalfPageUp   Action
	HalfPageDown Action
	Top          Action
	Bottom       Action
	Open         Action
	CopyURL      Action
	Close        Action
}

// DefaultDiffViewKeyMap is the default keybinding set for the diff view.
var DefaultDiffViewKeyMap = DiffViewKeyMap{
	PrevFile:     Act("p", "prev file", PriorityCore, CategoryNavigate),
	NextFile:     Act("n", "next file", PriorityCore, CategoryNavigate),
	ScrollUp:     Act("↑/k", "scroll up", PriorityCore, CategoryNavigate, "up", "k"),
	ScrollDown:   Act("↓/j", "scroll down", PriorityCore, CategoryNavigate, "down", "j"),
	HalfPageUp:   Act("^u", "½ page up", PriorityModal, CategoryNavigate, "ctrl+u"),
	HalfPageDown: Act("^d", "½ page down", PriorityModal, CategoryNavigate, "ctrl+d"),
	Top:          Act("g", "top", PriorityModal, CategoryNavigate),
	Bottom:       Act("G", "bottom", PriorityModal, CategoryNavigate),
	Open:         actOpenMR,
	CopyURL:      actCopy,
	Close:        Act("d/esc", "close", PriorityCore, CategoryGeneral, "d", "esc"),
}

// DiffViewCtx is the full-screen diff view context.
var DiffViewCtx = NewContext("diff", "Diff", &DefaultDiffViewKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Diff),
	WithFooterGroup("p/n", "file", &DefaultDiffViewKeyMap.PrevFile, &DefaultDiffViewKeyMap.NextFile),
	WithFooterGroup("↑↓", "scroll", &DefaultDiffViewKeyMap.ScrollUp, &DefaultDiffViewKeyMap.ScrollDown),
)

// SettingsKeyMap holds keybindings for the settings panel.
//
// There is deliberately no confirm/apply key: every edit emits
// SettingsAppliedMsg the moment it is made, so the panel has nothing left to
// commit and Close only dismisses it. A second key routed through activate()
// would re-fire the toggle under the cursor on its way out.
type SettingsKeyMap struct {
	Up        Action
	Down      Action
	Left      Action
	Right     Action
	PrevTab   Action
	NextTab   Action
	Toggle    Action
	Compact   Action // Filters tab only: full name vs. bare @username
	SelectAll Action // Filters tab list columns only: select all / clear all
	Close     Action
}

// DefaultSettingsKeyMap is the default keybinding set for the settings panel.
var DefaultSettingsKeyMap = SettingsKeyMap{
	Up:        Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
	Down:      Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j"),
	Left:      Act("←/h", "left", PriorityCore, CategoryNavigate, "left", "h"),
	Right:     Act("→/l", "right", PriorityCore, CategoryNavigate, "right", "l"),
	PrevTab:   Act("shift+tab", "prev tab", PriorityModal, CategoryView),
	NextTab:   Act("tab", "next tab", PriorityCore, CategoryView),
	Toggle:    Act("space", "toggle", PriorityCore, CategoryAct),
	Close:     Act(",/esc", "close", PriorityCore, CategoryGeneral, ",", "esc"),
	Compact:   Act("n", "names/@ids", PriorityModal, CategoryView),
	SelectAll: Act("^a", "select/clear all", PriorityModal, CategoryAct, "ctrl+a"),
}

// SettingsCtx is the settings-panel context.
var SettingsCtx = NewContext("settings", "Settings", &DefaultSettingsKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Settings),
	WithFooterGroup("↑↓←→", "move",
		&DefaultSettingsKeyMap.Up, &DefaultSettingsKeyMap.Down,
		&DefaultSettingsKeyMap.Left, &DefaultSettingsKeyMap.Right),
)

// ReviewerEditorKeyMap holds keybindings for the reviewer editor overlay
// (list mode; the search sub-mode uses ReviewerSearchKeyMap). Tab switches to
// the sibling-MR panel — present whenever the focused MR shares a JIRA key
// with other open MRs, empty otherwise.
type ReviewerEditorKeyMap struct {
	Up             Action
	Down           Action
	Tab            Action
	ToggleApprover Action
	Remove         Action
	Search         Action
	SetTeam        Action
	Confirm        Action
	Close          Action
}

// DefaultReviewerEditorKeyMap is the default keybinding set for the reviewer editor.
var DefaultReviewerEditorKeyMap = ReviewerEditorKeyMap{
	Up:             Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
	Down:           Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j"),
	Tab:            Act("tab", "siblings", PriorityCommon, CategoryNavigate),
	ToggleApprover: Act("space", "approver", PriorityCore, CategoryAct),
	Remove:         Act("d", "remove", PriorityCommon, CategoryAct, "d", "delete"),
	Search:         Act("/", "search", PriorityCommon, CategoryAct),
	SetTeam:        Act("T", "set team", PriorityCommon, CategoryAct),
	Confirm:        Act("↵", "save", PriorityCore, CategoryGeneral, "enter"),
	Close:          Act("a/esc", "cancel", PriorityCore, CategoryGeneral, "a", "esc"),
}

// ReviewerEditorCtx is the reviewer editor (list mode) context.
var ReviewerEditorCtx = NewContext("reviewer-editor", "Reviewers", &DefaultReviewerEditorKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Reviewers),
	WithFooterGroup("↑↓", "move", &DefaultReviewerEditorKeyMap.Up, &DefaultReviewerEditorKeyMap.Down),
)

// ReviewerSiblingsKeyMap holds keybindings for the reviewer editor's sibling
// panel, a mode of the editor that answers to a subset of the list's keys: the
// rest are inert there. Its actions are the list's own, except Tab, which
// switches back to the reviewers rather than on to the siblings.
type ReviewerSiblingsKeyMap struct {
	Up      Action
	Down    Action
	Tab     Action
	Confirm Action
	Close   Action
}

// DefaultReviewerSiblingsKeyMap is the default keybinding set for the sibling
// panel.
var DefaultReviewerSiblingsKeyMap = ReviewerSiblingsKeyMap{
	Up:      DefaultReviewerEditorKeyMap.Up,
	Down:    DefaultReviewerEditorKeyMap.Down,
	Tab:     Act("tab", "reviewers", PriorityCommon, CategoryNavigate),
	Confirm: DefaultReviewerEditorKeyMap.Confirm,
	Close:   DefaultReviewerEditorKeyMap.Close,
}

// ReviewerSiblingsCtx is the reviewer editor's sibling-panel context.
var ReviewerSiblingsCtx = NewContext("reviewer-siblings", "Reviewer siblings", &DefaultReviewerSiblingsKeyMap,
	WithOpenedBy(&DefaultReviewerEditorKeyMap.Tab),
	WithFooterGroup("↑↓", "move", &DefaultReviewerSiblingsKeyMap.Up, &DefaultReviewerSiblingsKeyMap.Down),
)

// ReviewerSearchKeyMap holds keybindings for the reviewer editor's search
// sub-mode. Navigation is arrow-only: j/k/v/q must insert characters into the
// query, not move the cursor or close anything.
type ReviewerSearchKeyMap struct {
	Up      Action
	Down    Action
	Select  Action
	Confirm Action
	Cancel  Action
}

// DefaultReviewerSearchKeyMap is the default keybinding set for reviewer search.
var DefaultReviewerSearchKeyMap = ReviewerSearchKeyMap{
	Up:      Act("↑", "up", PriorityCore, CategoryNavigate, "up"),
	Down:    Act("↓", "down", PriorityCore, CategoryNavigate, "down"),
	Select:  Act("space", "select", PriorityCore, CategoryAct),
	Confirm: Act("↵", "add", PriorityCore, CategoryGeneral, "enter"),
	Cancel:  Act("esc", "cancel", PriorityCore, CategoryGeneral),
}

// ReviewerSearchCtx is the reviewer-search context; it captures text.
var ReviewerSearchCtx = NewContext("reviewer-search", "Reviewer search", &DefaultReviewerSearchKeyMap,
	WithOpenedBy(&DefaultReviewerEditorKeyMap.Search),
	WithCapturesText(),
	WithFooterGroup("↑↓", "move", &DefaultReviewerSearchKeyMap.Up, &DefaultReviewerSearchKeyMap.Down),
)

// BatchPreviewKeyMap holds keybindings for the batch preview screen.
type BatchPreviewKeyMap struct {
	Up        Action
	Down      Action
	Toggle    Action
	ToggleAll Action
	Confirm   Action
	Back      Action
}

// DefaultBatchPreviewKeyMap is the default keybinding set for the batch preview screen.
var DefaultBatchPreviewKeyMap = BatchPreviewKeyMap{
	Up:        Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
	Down:      Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j"),
	Toggle:    Act("space", "include", PriorityCore, CategoryAct),
	ToggleAll: Act("^a", "all/none", PriorityCore, CategoryAct, "ctrl+a"),
	Confirm:   Act("↵", "apply", PriorityCore, CategoryGeneral, "enter"),
	Back:      Act("esc", "back", PriorityCore, CategoryGeneral),
}

// BatchPreviewCtx is the batch preview context.
var BatchPreviewCtx = NewContext("batch-preview", "Batch preview", &DefaultBatchPreviewKeyMap,
	WithFooterGroup("↑↓", "move", &DefaultBatchPreviewKeyMap.Up, &DefaultBatchPreviewKeyMap.Down),
)

// ConfirmKeyMap holds keybindings for the reusable yes/no dialog.
type ConfirmKeyMap struct {
	Switch  Action
	Select  Action
	Confirm Action
	Cancel  Action
}

// DefaultConfirmKeyMap is the default keybinding set for the yes/no dialog.
var DefaultConfirmKeyMap = ConfirmKeyMap{
	Switch:  Act("←→/hl/tab", "choose", PriorityCore, CategoryNavigate, "left", "right", "h", "l", "tab", "shift+tab"),
	Select:  Act("↵", "select", PriorityCore, CategoryGeneral, "enter"),
	Confirm: Act("y", "confirm", PriorityCore, CategoryGeneral, "y"),
	Cancel:  Act("esc/n", "cancel", PriorityCore, CategoryGeneral, "esc", "n"),
}

// ConfirmCtx is the yes/no dialog context. The dialog is modal: it answers to
// its own keys only, so q and ? do nothing while it is open.
var ConfirmCtx = NewContext("confirm", "Confirm", &DefaultConfirmKeyMap, WithModal())

// ActionsMenuKeyMap holds keybindings for the actions menu. The menu also
// answers to the direct key of every row it lists; those keys come from the
// listed actions themselves, so none of them may be bound here
// (TestActionsMenu_RowKeysNeverCollideWithTheMenusOwnKeys).
type ActionsMenuKeyMap struct {
	Up    Action
	Down  Action
	Run   Action
	Close Action
}

// DefaultActionsMenuKeyMap is the default keybinding set for the actions menu.
var DefaultActionsMenuKeyMap = ActionsMenuKeyMap{
	Up:    Act("↑/k", "up", PriorityCore, CategoryNavigate, "up", "k"),
	Down:  Act("↓/j", "down", PriorityCore, CategoryNavigate, "down", "j"),
	Run:   Act("↵", "run", PriorityCore, CategoryAct, "enter"),
	Close: Act("space/esc", "close", PriorityCore, CategoryGeneral, "space", "esc"),
}

// ActionsMenuCtx sits on top of the stack while the actions menu is open. It is
// not modal: help and the quit dialog stay reachable above it.
var ActionsMenuCtx = NewContext("actions-menu", "Actions", &DefaultActionsMenuKeyMap,
	WithOpenedBy(&DefaultBoardKeyMap.Actions),
	WithFooterGroup("↑↓", "move", &DefaultActionsMenuKeyMap.Up, &DefaultActionsMenuKeyMap.Down),
)

// CustomCommands owns resolving a keypress to its configured external
// command end to end (docs/adr/0004-external-command-launcher.md): Context
// exposes the keybinding context for the stack, footer, and help modal;
// Resolve finds the config.Command a keypress runs. Both are derived from the
// same construction pass, so no caller re-derives the correspondence between
// an Action and its config.Command (e.g. by re-deriving a shared slice index).
type CustomCommands struct {
	ctx      *Context
	byAction map[*Action]config.Command
}

// BuildCustomCommands builds a CustomCommands from cmds. Every configured
// command is PriorityModal (never competes for footer space), CategoryAct
// (grouped with refresh/open MR/reviewers/diff in the '?' help modal) and
// listed in the actions menu under MenuCommands. Callers
// push Context() above BoardCtx so a configured key colliding with a board
// default shadows it via the existing stacking rule.
func BuildCustomCommands(cmds []config.Command) *CustomCommands {
	actions := make([]*Action, 0, len(cmds))
	byAction := make(map[*Action]config.Command, len(cmds))
	for _, cmd := range cmds {
		a := Act(cmd.Key, cmd.Name, PriorityModal, CategoryAct).InMenu(MenuCommands)
		actions = append(actions, &a)
		byAction[&a] = cmd
	}
	return &CustomCommands{
		ctx:      NewDynamicContext("custom-commands", "Commands", actions, WithFooterTransparent()),
		byAction: byAction,
	}
}

// Context returns the keybinding context for the board stack.
func (c *CustomCommands) Context() *Context { return c.ctx }

// Resolve returns the configured command bound to msg's key, if any.
func (c *CustomCommands) Resolve(msg tea.KeyPressMsg) (config.Command, bool) {
	for _, a := range c.ctx.actions {
		if a.Match(msg) {
			return c.byAction[a], true
		}
	}
	return config.Command{}, false
}
