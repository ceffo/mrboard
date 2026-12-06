package tui

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
)

// Priority ranks an Action for inclusion in the footer. Lower values are
// filled into the status line first; PriorityModal actions never appear there
// and are only listed in the '?' help modal.
type Priority int

// Footer priorities, from never-dropped to modal-only.
const (
	PriorityPinned Priority = iota // survives the narrowest terminals
	PriorityCore                   // primary interactions (navigation, open/close)
	PriorityCommon                 // frequent actions
	PriorityModal                  // help modal only, never in the footer
)

// Category groups actions inside the '?' help modal.
type Category int

// Help-modal categories; the modal renders them in this order.
const (
	CategoryNavigate Category = iota
	CategoryAct
	CategoryView
	CategoryGeneral
)

// categoryOrder fixes the column order of the help modal.
var categoryOrder = []Category{CategoryNavigate, CategoryAct, CategoryView, CategoryGeneral}

func (c Category) String() string {
	switch c {
	case CategoryNavigate:
		return "Navigate"
	case CategoryAct:
		return "Act"
	case CategoryView:
		return "View"
	case CategoryGeneral:
		return "General"
	default:
		return "Other"
	}
}

// MenuGroup places an Action in the actions menu ('space') under the heading
// that names the intent behind it. The zero value keeps the action out of the
// menu: navigation, panel keys and anything that does not act on the selected MR.
type MenuGroup int

// Actions-menu groups, in the order the menu lists them.
const (
	MenuNone     MenuGroup = iota // not an action on the selected MR
	MenuOpen                      // open or copy the MR or its ticket
	MenuReview                    // change who reviews it, or ask for review
	MenuFilter                    // narrow the board to the MR's author or ticket
	MenuCommands                  // user-configured external commands
)

func (g MenuGroup) String() string {
	switch g {
	case MenuOpen:
		return "open"
	case MenuReview:
		return "review"
	case MenuFilter:
		return "filter"
	case MenuCommands:
		return "commands"
	default:
		return ""
	}
}

// Action is the single definition of one user-invokable command: its keys,
// its static help label, its footer priority, its help-modal category and its
// actions-menu group. Dispatch, footer, help modal and actions menu all
// consume the same value.
type Action struct {
	key.Binding
	Priority Priority
	Category Category
	// Menu lists the action in the actions menu under that group; MenuNone
	// (the zero value) keeps it out.
	Menu MenuGroup
	// Outward marks an action that writes outside mrboard (GitLab, Teams,
	// Homebrew). The grammar requires it to ask before it does; a registry test
	// proves each marked action opens a confirmation.
	Outward bool
	// menuOnly marks an action with no direct key: the actions menu is its only
	// way in. See ActMenuOnly.
	menuOnly bool

	// unavailable is non-nil while the action is turned off; see Disable.
	unavailable *Unavailable
}

// InMenu returns the action listed in the actions menu under group.
func (a Action) InMenu(group MenuGroup) Action {
	a.Menu = group
	return a
}

// WritesOutside returns the action marked as writing outside mrboard.
func (a Action) WritesOutside() Action {
	a.Outward = true
	return a
}

// MenuOnly reports whether the action has no direct key and is reachable from
// the actions menu alone.
func (a Action) MenuOnly() bool { return a.menuOnly }

// menuOnlyKeyPrefix starts the raw key of a menu-only action. No terminal sends
// a key with this name, so the action cannot be pressed, yet the menu still
// runs it the way it runs every action: by dispatching its key.
const menuOnlyKeyPrefix = "menu:"

// menuOnlyHelpKey is how help and the generated reference show a menu-only
// action's key column.
const menuOnlyHelpKey = "menu"

// UnavailableKind says why an action is turned off.
type UnavailableKind int

// Kinds of unavailability.
const (
	// UnavailableByConfig: a setting is missing; Reason names it.
	UnavailableByConfig UnavailableKind = iota + 1
	// UnavailableRightNow: the current state (e.g. the selected MR) rules the
	// action out; Reason says what.
	UnavailableRightNow
)

// Unavailable is the recorded reason an action is turned off.
type Unavailable struct {
	Kind   UnavailableKind
	Reason string
}

// Disable turns the action off, recording why. It is the only way to turn an
// action off: a disabled action never matches a key, never appears in the
// footer, and is listed dimmed with its reason in help. Panics on an empty
// reason, since an action that vanishes without explanation is a bug.
func (a *Action) Disable(kind UnavailableKind, reason string) {
	if reason == "" {
		panic(fmt.Sprintf("keymap: action %q disabled without a reason", a.Help().Desc))
	}
	a.unavailable = &Unavailable{Kind: kind, Reason: reason}
	a.SetEnabled(false)
}

// Enable turns the action back on and forgets any recorded reason.
func (a *Action) Enable() {
	a.unavailable = nil
	a.SetEnabled(true)
}

// Unavailable reports why the action is turned off, and whether it is.
func (a Action) Unavailable() (Unavailable, bool) {
	if a.unavailable == nil {
		return Unavailable{}, false
	}
	return *a.unavailable, true
}

// Match reports whether the pressed key triggers this action.
func (a Action) Match(k fmt.Stringer) bool { return key.Matches(k, a.Binding) }

// Act builds an Action. helpKey is the display form ("↑/k"), label the static
// verb ("scroll up" — never state), keys the raw bubbletea key names. When
// keys is empty, helpKey doubles as the single raw key.
func Act(helpKey, label string, pri Priority, cat Category, keys ...string) Action {
	if len(keys) == 0 {
		keys = []string{helpKey}
	}
	return Action{
		Binding:  key.NewBinding(key.WithKeys(keys...), key.WithHelp(helpKey, label)),
		Priority: pri,
		Category: cat,
	}
}

// ActMenuOnly builds an action that has no direct key and lives in the actions
// menu under group: a rare action, or one that writes outside mrboard, that a
// stray key press must never reach. Its raw key is the label behind
// menuOnlyKeyPrefix, which only the menu can send.
func ActMenuOnly(label string, group MenuGroup, cat Category) Action {
	a := Act(menuOnlyHelpKey, label, PriorityModal, cat, menuOnlyKeyPrefix+label).InMenu(group)
	a.menuOnly = true
	return a
}

// footerGroup collapses several actions into one status-line item (e.g. four
// arrow bindings into "↑↓←→ move"). The help modal still lists members
// individually.
type footerGroup struct {
	helpKey string
	label   string
	members []*Action
}

// Context is a named set of actions that owns key input while active.
// Contexts are stacked (base at the bottom, focused overlay on top); a key
// bound higher in the stack shadows the same key lower down.
type Context struct {
	name         string
	title        string
	capturesText bool // a focused text input consumes printable keys
	modal        bool // a dialog answers to its own keys only
	root         bool // the bottom screen: there is nothing to go back to
	openedBy     *Action
	actions      []*Action
	groups       []footerGroup
	// footerTransparent: see WithFooterTransparent.
	footerTransparent bool
	byKey             map[string]string // raw key → field name, for conflict checks
}

// ContextOpt customises a Context at construction time.
type ContextOpt func(*Context)

// WithCapturesText marks the context as owning a focused text input: printable
// keys (including '?' and 'q') must reach the input, so base-context actions
// are suppressed while it is on top of the stack.
func WithCapturesText() ContextOpt {
	return func(c *Context) { c.capturesText = true }
}

// WithModal marks the context as a dialog that answers to its own keys only:
// base-context actions (help, quit) are suppressed while it is on top of the
// stack, and the footer shows just the dialog's own keys.
func WithModal() ContextOpt {
	return func(c *Context) { c.modal = true }
}

// WithRoot marks the context as a root screen (the always-on base, the board):
// nothing sits below it, so it need not bind esc.
func WithRoot() ContextOpt {
	return func(c *Context) { c.root = true }
}

// WithOpenedBy links the context to the action that opens it. The grammar says
// a panel closes with the key that opened it; the link lets a registry test
// check that for every panel. It does not change dispatch.
func WithOpenedBy(opener *Action) ContextOpt {
	return func(c *Context) { c.openedBy = opener }
}

// WithFooterTransparent marks a context that adds key bindings to the stack
// without owning the status line: the footer renders the nearest context below
// it that does. Its own bindings still shadow lower contexts for dispatch.
func WithFooterTransparent() ContextOpt {
	return func(c *Context) { c.footerTransparent = true }
}

// WithFooterGroup renders the given member actions as a single footer item.
func WithFooterGroup(helpKey, label string, members ...*Action) ContextOpt {
	return func(c *Context) {
		c.groups = append(c.groups, footerGroup{helpKey: helpKey, label: label, members: members})
	}
}

// allContexts is the registry populated by NewContext; the conflict test
// walks it so every context defined in keys.go is checked automatically.
var allContexts []*Context

// AllContexts returns every registered context.
func AllContexts() []*Context { return allContexts }

// NewContext registers a context. keymap must be a pointer to a struct whose
// Action fields define the context's bindings; they are enumerated by
// reflection in declaration order, so adding a field is the only step needed
// to register a new binding. Panics if two actions within the context claim
// the same key — intra-context conflicts are always bugs (cross-context
// shadowing is legal: the higher context wins).
func NewContext(name, title string, keymap any, opts ...ContextOpt) *Context {
	v := reflect.ValueOf(keymap)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		panic(fmt.Sprintf("keymap %q: NewContext requires a pointer to a struct", name))
	}
	c := &Context{name: name, title: title, byKey: map[string]string{}}
	elem := v.Elem()
	actionType := reflect.TypeOf(Action{})
	for i := range elem.NumField() {
		if elem.Field(i).Type() != actionType {
			panic(fmt.Sprintf("keymap %q: field %s is not an Action", name, elem.Type().Field(i).Name))
		}
		a, ok := elem.Field(i).Addr().Interface().(*Action)
		if !ok {
			panic(fmt.Sprintf("keymap %q: field %s is not addressable", name, elem.Type().Field(i).Name))
		}
		fieldName := elem.Type().Field(i).Name
		for _, k := range a.Keys() {
			if prev, dup := c.byKey[k]; dup {
				panic(fmt.Sprintf("keymap %q: key %q bound to both %s and %s", name, k, prev, fieldName))
			}
			c.byKey[k] = fieldName
		}
		c.actions = append(c.actions, a)
	}
	for _, o := range opts {
		o(c)
	}
	allContexts = append(allContexts, c)
	return c
}

// NewDynamicContext builds a context from an explicit slice of actions rather
// than reflecting over a keymap struct's fields — for action sets whose count
// and keys are only known at runtime (e.g. user-configured commands, see
// docs/adr/0004-external-command-launcher.md). It builds the same byKey map as
// NewContext, so footerItems, helpSections, and cross-context shadowing all
// work unchanged; unlike NewContext it is not added to allContexts, since that
// registry is for the fixed, compile-time set of contexts TestNoKeyConflicts
// walks, not ones rebuilt per config load. Panics on an intra-context key
// collision, the same invariant NewContext enforces — configured-command key
// collisions are expected to be rejected earlier, at config load time.
func NewDynamicContext(name, title string, actions []*Action, opts ...ContextOpt) *Context {
	c := &Context{name: name, title: title, byKey: map[string]string{}}
	for _, a := range actions {
		label := a.Help().Desc
		for _, k := range a.Keys() {
			if prev, dup := c.byKey[k]; dup {
				panic(fmt.Sprintf("keymap %q: key %q bound to both %s and %s", name, k, prev, label))
			}
			c.byKey[k] = label
		}
		c.actions = append(c.actions, a)
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Name returns the context's slug identifier.
func (c *Context) Name() string { return c.name }

// Title returns the display title used in the help modal header.
func (c *Context) Title() string { return c.title }

// Root reports whether the context is a root screen, with nothing to go back to.
func (c *Context) Root() bool { return c.root }

// OpenedBy returns the action that opens the context, or nil when none is
// linked.
func (c *Context) OpenedBy() *Action { return c.openedBy }

// CapturesText reports whether a focused text input owns printable keys.
func (c *Context) CapturesText() bool { return c.capturesText }

// ownsKeys reports whether the context consumes every key, so the base
// context's actions are unreachable and not shown: a text input or a dialog.
func (c *Context) ownsKeys() bool { return c.capturesText || c.modal }

// binds reports whether the context claims the given raw key (used for
// shadowing checks against lower stack entries).
func (c *Context) binds(rawKey string) bool {
	_, ok := c.byKey[rawKey]
	return ok
}

// footerItem is one candidate entry for the status line.
type footerItem struct {
	key      string
	label    string
	priority Priority
}

// footerItems returns the context's footer candidates sorted by
// (priority, declaration order), with grouped actions collapsed into their
// group entry and modal-only or disabled actions excluded.
func (c *Context) footerItems() []footerItem {
	items := c.items(false)
	sort.SliceStable(items, func(i, j int) bool { return items[i].priority < items[j].priority })
	return items
}

// hintItems returns every enabled action of the context in declaration order,
// grouped actions collapsed into their group entry. Unlike footerItems it keeps
// modal-only actions: a popup's own hint line lists all the keys the popup
// answers to, not just those worth a footer slot.
func (c *Context) hintItems() []footerItem { return c.items(true) }

// items collects the context's key/label items in declaration order. Modal-only
// actions are included only when withModal is set; a footer group always yields
// its entry at the position of its first enabled member.
func (c *Context) items(withModal bool) []footerItem {
	groupOf := map[*Action]*footerGroup{}
	groupHead := map[*footerGroup]*Action{}
	for gi := range c.groups {
		g := &c.groups[gi]
		for _, m := range g.members {
			groupOf[m] = g
		}
	}
	// The group renders at the position of its first-declared enabled member.
	for _, a := range c.actions {
		if g, ok := groupOf[a]; ok && groupHead[g] == nil && a.Enabled() {
			groupHead[g] = a
		}
	}

	var items []footerItem
	for _, a := range c.actions {
		if !a.Enabled() {
			continue
		}
		if g, ok := groupOf[a]; ok {
			if groupHead[g] == a {
				items = append(items, footerItem{key: g.helpKey, label: g.label, priority: a.Priority})
			}
			continue
		}
		if a.Priority == PriorityModal && !withModal {
			continue
		}
		items = append(items, footerItem{key: a.Help().Key, label: a.Help().Desc, priority: a.Priority})
	}
	return items
}

// hintSep separates items on every key-hint line: the footer and the popups'
// own hint lines.
const hintSep = " • "

// plain is the item's unstyled "key label" text.
func (it footerItem) plain() string { return it.key + " " + it.label }

// renderHints renders the popup hint line of ctx: every enabled action as
// "key label", joined like the footer's items and indented to the popup's
// content margin. The caller styles it.
func renderHints(ctx *Context) string {
	items := ctx.hintItems()
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = it.plain()
	}
	return "  " + strings.Join(parts, hintSep)
}

// unavailableAction returns the turned-off action that rawKey would have
// triggered in stack (bottom → top), with the reason it is off. It follows the
// same precedence as dispatch: the highest context claiming the key decides,
// so a key a higher context handles is never reported, and nothing below a
// context that owns all key input is considered.
func unavailableAction(stack []*Context, rawKey string) (*Action, Unavailable, bool) {
	for i := len(stack) - 1; i >= 0; i-- {
		ctx := stack[i]
		if i < len(stack)-1 && stack[len(stack)-1].ownsKeys() {
			break
		}
		if !ctx.binds(rawKey) {
			continue
		}
		for _, a := range ctx.actions {
			if !slices.Contains(a.Keys(), rawKey) {
				continue
			}
			if off, isOff := a.Unavailable(); isOff {
				return a, off, true
			}
			return nil, Unavailable{}, false
		}
	}
	return nil, Unavailable{}, false
}

// menuRow is one row of the actions menu. rawKey is the key the root model
// dispatches to run the action; key is its display form. unavailable is the
// reason the action is turned off, empty while it is available.
type menuRow struct {
	group       MenuGroup
	key         string
	rawKey      string
	label       string
	unavailable string
}

// menuRows lists the actions menu's rows for a context stack (bottom → top):
// every action carrying a menu group, available or not, that a key press would
// actually reach. It follows the shadowing rule of helpSections, so a
// configured command that takes over a board key replaces that board action.
// Rows are grouped in MenuGroup order, and keep stack then declaration order
// inside a group.
func menuRows(stack []*Context) []menuRow {
	perContext := make([][]menuRow, len(stack))
	claimed := map[string]bool{}
	for i := len(stack) - 1; i >= 0; i-- {
		ctx := stack[i]
		if i < len(stack)-1 && stack[len(stack)-1].ownsKeys() {
			break
		}
		for _, a := range ctx.actions {
			if a.Menu == MenuNone || slices.ContainsFunc(a.Keys(), func(k string) bool { return claimed[k] }) {
				continue
			}
			off, _ := a.Unavailable()
			displayKey := a.Help().Key
			if a.menuOnly {
				displayKey = "" // no direct key to teach: the row is the way in
			}
			perContext[i] = append(perContext[i], menuRow{
				group:       a.Menu,
				key:         displayKey,
				rawKey:      a.Keys()[0],
				label:       a.Help().Desc,
				unavailable: off.Reason,
			})
		}
		for k := range ctx.byKey {
			claimed[k] = true
		}
	}
	rows := slices.Concat(perContext...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].group < rows[j].group })
	return rows
}

// helpEntry is one key/label row of the help modal. unavailable is the reason
// the action is turned off, empty while it is available.
type helpEntry struct {
	key         string
	rawKey      string // the key dispatched to run the action
	label       string
	unavailable string
}

// helpSection is one category column of the help modal.
type helpSection struct {
	title   string
	entries []helpEntry
}

// helpSections builds the '?' modal content for a context stack
// (bottom → top). Actions lower in the stack are hidden when a higher context
// claims any of their keys (shadowing) or when the top context captures text.
func helpSections(stack []*Context) []helpSection {
	byCat := map[Category][]helpEntry{}
	claimed := map[string]bool{}
	for i := len(stack) - 1; i >= 0; i-- {
		ctx := stack[i]
		if i < len(stack)-1 && stack[len(stack)-1].ownsKeys() {
			break // text input on top: lower contexts are unreachable
		}
		for _, a := range ctx.actions {
			off, isOff := a.Unavailable()
			if !isOff && !a.Enabled() {
				continue
			}
			shadowed := false
			for _, k := range a.Keys() {
				if claimed[k] {
					shadowed = true
					break
				}
			}
			if shadowed {
				continue
			}
			byCat[a.Category] = append(byCat[a.Category],
				helpEntry{
					key: a.Help().Key, rawKey: a.Keys()[0], label: a.Help().Desc, unavailable: off.Reason,
				})
		}
		for k := range ctx.byKey {
			claimed[k] = true
		}
	}

	var sections []helpSection
	for _, cat := range categoryOrder {
		if entries := byCat[cat]; len(entries) > 0 {
			sections = append(sections, helpSection{title: cat.String(), entries: entries})
		}
	}
	return sections
}
