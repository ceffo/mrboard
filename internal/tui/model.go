package tui

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/toast"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/changelog"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	"github.com/ceffo/mrboard/internal/domain/service/ticketsvc"
	"github.com/ceffo/mrboard/internal/domain/service/updatesvc"
	ilog "github.com/ceffo/mrboard/internal/log"
	"github.com/ceffo/mrboard/pkg/theme"
)

// sortField identifies which MR attribute to sort by.
type sortField int

const (
	sortByRepoIID sortField = iota
	sortByAssignee
	sortByAge
	numSortFields
)

// Sort field string keys used in persisted state.
const (
	sortKeyRepoIID  = "repo_iid"
	sortKeyAssignee = "assignee"
	sortKeyAge      = "age"
)

func (f sortField) next() sortField { return (f + 1) % numSortFields }

func (f sortField) display() string {
	switch f {
	case sortByAssignee:
		return sortKeyAssignee
	case sortByAge:
		return sortKeyAge
	default:
		return "repo·id"
	}
}

func (f sortField) stateKey() string {
	switch f {
	case sortByAssignee:
		return sortKeyAssignee
	case sortByAge:
		return sortKeyAge
	default:
		return sortKeyRepoIID
	}
}

func sortFieldFromState(s string) sortField {
	switch s {
	case sortKeyAssignee:
		return sortByAssignee
	case sortKeyAge:
		return sortByAge
	default:
		return sortByRepoIID
	}
}

// sortLabel returns the footer label for the current sort state.
func sortLabel(field sortField, desc bool) string {
	dir := "↑"
	if desc {
		dir = "↓"
	}
	return field.display() + dir
}

// advanceSort cycles to the next sort state.
// Pressing s once flips direction; pressing again on the new direction advances the field.
// Cycle: (field, asc) → (field, desc) → (nextField, asc) → …
func advanceSort(field sortField, desc bool) (sortField, bool) {
	if !desc {
		return field, true
	}
	return field.next(), false
}

const (
	detailWidthRatio   = 40  // percent of total width for the detail panel
	detailWidthDivisor = 100 // divisor for percentage calculation
	fetchTimeout       = 60 * time.Second
	ticketFetchTimeout = 30 * time.Second
	toastWidth         = 50
	toastMinWidth      = 30
	toastQueueDepth    = 16
	toastDuration      = 4 * time.Second
)

type appState int

const (
	stateLoading appState = iota
	stateBoard
	stateError
)

const (
	defaultBoardWidth  = 80
	defaultBoardHeight = 24
	headerHeight       = 1
	footerHeight       = 1
	chromeHeight       = headerHeight + footerHeight
)

// tickMsg is sent every minute to refresh displayed durations.
type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(time.Minute, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// refreshTickMsg fires the recurring background auto-refresh (docs/adr/0005,
// "Refresh cadence") — distinct from tickMsg above, which only re-renders
// duration strings and never triggers a fetch.
type refreshTickMsg struct{ gen int }

// refreshTickCmd schedules the next auto-refresh tick. gen ties the tick to
// the schedule that produced it: resetRefreshTimer bumps Model.refreshGen on
// a manual refresh, so a tick from a schedule that predates it arrives with a
// stale gen and is dropped instead of firing early (see handleRefreshTick).
// interval <= 0 disables auto-refresh entirely.
func refreshTickCmd(interval time.Duration, gen int) tea.Cmd {
	if interval <= 0 {
		return nil
	}
	return tea.Tick(interval, func(time.Time) tea.Msg {
		return refreshTickMsg{gen: gen}
	})
}

// FetchResultMsg carries the result of a successful (or partial) fetch.
// FetchStartedAt is stamped when the fetch was dispatched (not when it
// returned); the dirty-set guard compares it against each entry in
// Model.dirty to tell a stale landing snapshot from a confirming one
// (docs/adr/0005, "The write race that ungating creates").
//
// Seq is the value of Model.fetchSeq at dispatch time. startFetch cancels any
// fetch already in flight, and a cancelled fetch returns almost immediately
// with a partial result plus context.Canceled errors — Cmd goroutines are not
// ordered, so that degraded result can land after the newer fetch's good one.
// Update drops any result whose Seq no longer matches Model.fetchSeq. The boot
// fetch from makeFetchCmd leaves Seq at 0, matching fetchSeq's zero value.
type FetchResultMsg struct {
	MRs            []domain.MergeRequest
	Errors         []error
	FetchStartedAt time.Time
	Seq            int
	// MergedSince is the date the fetch listed merged MRs since; zero when it
	// listed open MRs only.
	MergedSince time.Time
}

// FetchErrMsg carries a fatal fetch error (e.g. network down, bad token).
type FetchErrMsg struct{ Err error }

// DetailFetchResultMsg carries the description and threads for a single MR.
type DetailFetchResultMsg struct {
	ProjectID   int
	MRIID       int
	Description string
	Threads     []domain.Thread
	Err         error
}

// NotifyResultMsg carries the result of a webhook notification attempt.
type NotifyResultMsg struct {
	Err error
}

// CommandResultMsg carries the outcome of a configured external command run via
// tea.ExecProcess (docs/adr/0004-external-command-launcher.md). Err covers both
// a missing binary (*exec.Error) and a non-zero exit (*exec.ExitError) uniformly.
type CommandResultMsg struct {
	CommandName string
	Err         error
	Stderr      string // tail of a detached command's stderr; "" for foreground commands
	// MR is the MR a foreground command ran on: the handler refetches it on any
	// exit, since the command may have changed its state. Zero for a detached
	// command or an unresolved argv, which refresh nothing.
	MR domain.MRKey
}

// commandRefreshResultMsg carries the single-MR refetch that follows a
// foreground command's exit. FetchStartedAt plays the role it plays in
// FetchResultMsg for the dirty-set guard (docs/adr/0005).
type commandRefreshResultMsg struct {
	Key            domain.MRKey
	MR             domain.MergeRequest
	Err            error
	FetchStartedAt time.Time
}

// TicketIssueTypeMsg carries the result of a background issue-type fetch.
type TicketIssueTypeMsg struct {
	IssueKey  string
	IssueType string // "" on error or not found
	Err       error
}

// SprintIssueKeysMsg carries the result of a background active-sprint key fetch.
type SprintIssueKeysMsg struct {
	Keys []string // nil when no active sprint exists
	// Sprint is the active sprint the keys belong to; nil when none exists.
	Sprint *ticketsvc.Sprint
	Err    error
}

// TicketLinkResultMsg carries the result of a background UpsertRemoteLink call.
type TicketLinkResultMsg struct {
	IssueKey string
	GlobalID string
	Err      error
}

// TicketDescriptionLinkResultMsg carries the result of a background MR
// description back-link write — as opposed to TicketLinkResultMsg's remote
// link on the ticket tracker's own side.
type TicketDescriptionLinkResultMsg struct {
	ProjectID int
	MRIID     int
	IssueKey  string
	Err       error
}

// AutoAssignResultMsg carries the outcome of auto-assigning reviewers to a
// single MR (docs/adr/0009).
type AutoAssignResultMsg struct {
	ProjectID int
	MRIID     int
	IssueKey  string
	Reviewers []domain.User // team members the reviewer set was written with
	// Assigned is false when nothing was written because the MR had gained
	// reviewers since the board snapshot the candidates came from.
	Assigned bool
	Err      error
}

// TeamResolvedMsg carries the result of resolving team usernames to domain.Users at startup.
type TeamResolvedMsg struct {
	Roster           []domain.User
	InvalidUsernames []string // usernames that could not be resolved
	Err              error
}

// Options are session-scoped overrides passed via CLI flags.
// They are not persisted to the state file.
type Options struct {
	ThemeOverride string // --theme flag; "" means use state
	ModeOverride  string // --mode flag; "" means use state

	// PrecheckedUpdate is the result of an update check already performed
	// before the TUI started (root.go). When set, the version widget applies
	// it directly instead of forcing a second live check moments after the
	// first (docs/adr/0010-self-update-check.md). nil means no pre-launch
	// check was performed — the widget checks on its own as before.
	PrecheckedUpdate *updatesvc.Info

	// Changelog is the release history bundled into the binary, newest first,
	// Unreleased on top when the build had any. Empty means the build carries
	// none, and the What's new tab, badge and notices stay out of the way
	// (docs/adr/0018-changelog-entries.md).
	Changelog []changelog.Release
}

// Model is the root Bubble Tea model for mrboard.
type Model struct {
	state              appState
	header             headerWidget
	board              boardWidget
	footer             footerWidget
	sp                 spinnerWidget
	detail             detailWidget
	showDetail         bool
	settings           settingsWidget
	reviewerEditor     *reviewerEditorWidget
	batchPreview       *batchPreviewWidget
	versionw           *versionWidget
	confirm            *confirmWidget
	quitConfirm        *confirmWidget // quit dialog; outside the overlay slot so cancelling keeps the layer below
	diffView           diffViewWidget
	overlay            overlayRouter
	actionsMenu        *actionsMenu // 'space' actions menu; non-nil while open, above the layer it was opened from
	showHelp           bool         // '?' help modal open
	helpModal          helpModalWidget
	news               newsFeed     // the bundled changelog and what in it is unread
	lastSeen           string       // the persisted last-seen release; only a release build moves it
	keys               *BoardKeyMap // points at DefaultBoardKeyMap, shared with BoardCtx
	detailKeys         DetailKeyMap
	settingsKeys       SettingsKeyMap
	reviewerEditorKeys ReviewerEditorKeyMap
	batchPreviewKeys   BatchPreviewKeyMap
	confirmKeys        ConfirmKeyMap
	styles             Styles
	theme              theme.Theme[ColorKey]
	themeName          string // currently active theme name
	themeMode          string // "auto", "dark", "light"
	hasDarkBg          bool
	width              int
	height             int
	errors             []error
	errMsg             string
	cfg                *config.Config
	customCommands     *CustomCommands // user-configured external commands, see docs/adr/0004
	src                mrsvc.MergeRequestSource
	store              domain.StateStore
	allMRs             []domain.MergeRequest
	userMap            map[string]string
	currentUser        string
	viewMode           domain.ViewMode
	sortField          sortField
	sortDesc           bool
	filter             domain.FilterCriteria
	filteredTicket     string
	filteredAuthor     string
	includeReviewerMRs bool
	includeAssignedMRs bool // list the MRs the current user is assigned to in any project
	reviewerMRsInStore bool // true once allMRs contains reviewer-source MRs
	fetchCancel        context.CancelFunc
	baseCtx            context.Context
	logger             *slog.Logger
	isRefreshing       bool
	fetchSeq           int // bumped per dispatched fetch; see FetchResultMsg.Seq
	snapshotStore      domain.SnapshotStore
	snapshotWrittenAt  time.Time    // when the displayed data was captured; zero until a snapshot exists
	selected           domain.MRKey // single source of truth for board selection, see docs/adr/0005
	notifier           domain.Notifier
	approverClaims     mrsvc.ApproverClaims // nil when approver announcements are off
	newMRWindow        time.Duration        // how recent an MR's first approver set must be to count as news
	announce           announceTracker
	alerts             toast.Model
	ticketBaseURL      string
	keyMatcher         domain.TicketKeyMatcher          // shared ticket-key extraction, see cfg.Jira
	ticketEnricher     ticketsvc.TicketEnricher         // nil when the issue tracker is not configured
	ticketLinker       ticketsvc.TicketLinker           // nil when the issue tracker is not configured
	iconResolver       IssueTypeIconResolver            // maps issue type names to emoji
	teamRoster         []domain.User                    // resolved once at startup from type:user sources
	sprintIssueKeys    map[string]bool                  // active sprint keys; nil when no active sprint
	sprintFilterActive bool                             // true when S-key sprint filter is toggled on
	ticketIndex        map[string][]domain.MergeRequest // MRs by extracted issue key; rebuilt on every allMRs change
	ticketDescLinked   map[ticketDescLinkKey]bool       // description back-link dedup, this session only
	dirty              dirtySet                         // locally-written MRs unconfirmed by a fetch, see docs/adr/0005
	refreshInterval    time.Duration                    // auto-refresh cadence; <= 0 disables it, see docs/adr/0005
	refreshGen         int                              // bumped on manual refresh to invalidate pending ticks
	exitMessage        string                           // set on a successful self-update; printed after Run() returns
	loadView           loadViewWidget                   // review load view, docs/adr/0015 "TUI display mode"
	loadOpen           bool                             // the load view replaces the board; never persisted
	loadKeys           *LoadKeyMap                      // points at DefaultLoadKeyMap, shared with LoadCtx
	mergedStore        domain.MergedSnapshotStore       // nil when merged MRs are not persisted
	mergedMRs          []domain.MergeRequest            // merged MRs listed since mergedSince; never in allMRs
	mergedSince        time.Time                        // the sprint start mergedMRs were listed for
	sprint             *ticketsvc.Sprint                // last active sprint read; nil when none
	sprintRead         bool                             // a sprint read has answered at least once
	sprintErr          error                            // the last sprint read's error
	sprintMissing      bool                             // the last read found no sprint; m.sprint is kept
}

// ExitMessage returns the message to print after the terminal is restored,
// or "" for an ordinary quit. Set only by a successful self-update, since the
// process in memory is still the old binary until mrboard is relaunched
// (docs/adr/0010-self-update-check.md).
func (m Model) ExitMessage() string { return m.exitMessage }

// New creates a ready-to-run mrboard model. It loads persisted UI state from
// store; on error it logs and falls back to DefaultState().
func New(
	ctx context.Context,
	cfg *config.Config,
	src mrsvc.MergeRequestSource,
	store domain.StateStore,
	snapStore domain.SnapshotStore,
	notifier domain.Notifier,
	ticketEnricher ticketsvc.TicketEnricher,
	ticketLinker ticketsvc.TicketLinker,
	updateChecker updatesvc.UpdateChecker,
	version string,
	opts Options,
) Model {
	logger := ilog.FromContext(ctx)

	st, err := store.Load()
	if err != nil {
		logger.Error("statestore: load failed, using defaults", "err", err)
		st = domain.DefaultAppState()
	}

	// Resolve theme name and mode: flag overrides > state > defaults.
	themeName := st.ThemeName
	if themeName == "" {
		themeName = "default"
	}
	if opts.ThemeOverride != "" {
		themeName = opts.ThemeOverride
	}

	themeMode := st.ThemeMode
	if themeMode == "" {
		themeMode = themeModeAuto
	}
	if opts.ModeOverride != "" {
		themeMode = opts.ModeOverride
	}

	th := LoadThemeByName(themeName)

	// Default to dark; corrected by BackgroundColorMsg on first update.
	initialDark := themeMode == themeModeDark || themeMode != themeModeLight
	styles := NewStyles(th, initialDark)
	if cfg.LifetimeWarnAfter > 0 {
		styles.LifetimeWarn = cfg.LifetimeWarnAfter
	}
	if cfg.LifetimeErrorAfter > 0 {
		styles.LifetimeError = cfg.LifetimeErrorAfter
	}
	// The model shares the package-level board keymap with BoardCtx so that
	// enablement changes are visible to dispatch, footer, and help modal
	// alike. Enablement is set both ways to stay deterministic across tests.
	keys := &DefaultBoardKeyMap
	loadKeys := &DefaultLoadKeyMap
	applyConfigAvailability(keys, loadKeys, cfg, notifier, ticketEnricher)
	settleTicketKey(&keys.OpenTicket, cfg.Jira.InstanceURL, nil, "") // refined per focused MR by updateTicketKey

	sf := sortFieldFromState(st.SortField)

	viewMode := st.ViewMode
	if viewMode == domain.ViewMine && cfg.CurrentUser == "" {
		viewMode = domain.ViewAll
	}

	ir := NewIssueTypeIconResolver(cfg.Jira.IssueTypeIcons)
	km := domain.NewTicketKeyMatcher(cfg.Jira.CaseInsensitiveTicketMatch)

	versionw := newVersionWidget(
		ctx, styles, version, updateChecker, cfg.UpdateCheck.CacheTTL, &keys.Update, logger)
	versionw.setPrecheckedInfo(opts.PrecheckedUpdate)

	m := Model{
		state:              stateLoading,
		header:             newHeaderWidget(styles),
		board:              newBoardWidget(styles, defaultBoardWidth, defaultBoardHeight-chromeHeight, ir, km),
		footer:             newFooterWidget(styles, versionw),
		versionw:           versionw,
		helpModal:          newHelpModalWidget(styles, ir),
		sp:                 newSpinnerWidget(),
		detail:             newDetailWidget(styles),
		keys:               keys,
		detailKeys:         DefaultDetailKeyMap,
		settingsKeys:       DefaultSettingsKeyMap,
		reviewerEditorKeys: DefaultReviewerEditorKeyMap,
		batchPreviewKeys:   DefaultBatchPreviewKeyMap,
		confirmKeys:        DefaultConfirmKeyMap,
		diffView:           newDiffViewWidget(ctx, styles, DefaultDiffViewKeyMap, src),
		loadView:           newLoadViewWidget(styles, DefaultLoadKeyMap, loadSettingsFromState(st)),
		loadKeys:           loadKeys,
		styles:             styles,
		theme:              th,
		themeName:          themeName,
		themeMode:          themeMode,
		hasDarkBg:          initialDark,
		cfg:                cfg,
		customCommands:     BuildCustomCommands(cfg.Commands),
		src:                src,
		store:              store,
		currentUser:        cfg.CurrentUser,
		viewMode:           viewMode,
		sortField:          sf,
		sortDesc:           st.SortDesc,
		filter:             st.Filter,
		includeReviewerMRs: st.IncludeReviewerMRs,
		includeAssignedMRs: !st.ExcludeAssignedMRs,
		sprintFilterActive: st.SprintFilter && keys.Sprint.Enabled(),
		baseCtx:            ctx,
		logger:             logger,
		snapshotStore:      snapStore,
		notifier:           notifier,
		ticketBaseURL:      cfg.Jira.InstanceURL,
		keyMatcher:         km,
		ticketEnricher:     ticketEnricher,
		ticketLinker:       ticketLinker,
		ticketDescLinked:   make(map[ticketDescLinkKey]bool),
		announce:           newAnnounceTracker(),
		dirty:              newDirtySet(),
		refreshInterval:    cfg.RefreshInterval,
		iconResolver:       ir,
		alerts: toast.New(toastWidth, toast.FontUnicode, toastDuration).
			WithPosition(toast.TopRight).
			WithMinWidth(toastMinWidth).
			WithQueueDepth(toastQueueDepth),
	}
	m.header.SetSort(sortLabel(sf, st.SortDesc))
	m.applyNewsPlan(planNews(opts.Changelog, version, st.LastSeenVersion, st.Fresh), st)

	// Boot from the cached snapshot, at any age, so the board is interactive
	// immediately instead of showing stateLoading while the first fetch runs
	// (docs/adr/0005, "Non-blocking refresh"). A cold cache (nothing to draw)
	// leaves state at stateLoading, set above.
	if cachedMRs, writtenAt, err := snapStore.Load(); err != nil {
		logger.Error("snapshotstore: load failed, booting cold", "err", err)
	} else if len(cachedMRs) > 0 {
		m.state = stateBoard
		m.allMRs = cachedMRs
		m.snapshotWrittenAt = writtenAt
		m.isRefreshing = true // Init() always starts the first fetch
		m.reviewerMRsInStore = hasReviewerSourceMR(cachedMRs)
		m.applyTheme()
		m.applyMRFilter()
		m.updateTicketKey()
	}

	logger.Info("tui: starting", "version", version, "theme", themeName, "mode", themeMode, "view", int(viewMode))
	return m
}

// Init starts the spinner, fires the first data fetch, schedules the minute ticker,
// and resolves team usernames from type:user sources.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.sp.Init(),
		makeFetchCmd(m.baseCtx, m.src, m.fetchScope(), m.allMRs),
		tickCmd(),
		refreshTickCmd(m.refreshInterval, m.refreshGen),
		makeResolveTeamCmd(m.baseCtx, m.src, m.cfg),
		m.sprintFetchCmd(),
		m.versionw.Init(),
		m.newsNoticeCmd(),
	)
}

// sprintFetchCmd returns a Cmd that asks the enricher for current active-sprint
// issue keys, or nil when no JIRA board is configured. It is called on every
// trigger that should see a sprint rollover — boot, manual refresh, and the
// periodic refresh tick — because the enricher itself (not this caller) owns
// the policy for whether that ask reaches JIRA or is served from cache.
func (m Model) sprintFetchCmd() tea.Cmd {
	if m.ticketEnricher == nil || m.cfg.Jira.BoardID == 0 {
		return nil
	}
	return makeSprintFetchCmd(m.baseCtx, m.ticketEnricher, m.cfg.Jira.BoardID)
}

// makeFetchCmd returns a Cmd that fetches all MRs and a cancel func to abort it.
// The cancel is also called via defer inside the goroutine once the fetch finishes.
// previous is the last-known snapshot (nil on a cold boot), passed through so the
// adapter can skip re-fetching unchanged MRs (docs/adr/0005, "Two-phase conditional fetch").
// scope carries the fetch-scope settings (see Model.fetchScope).
func makeFetchCmd(base context.Context, src mrsvc.MergeRequestSource, scope mrsvc.FetchOptions,
	previous []domain.MergeRequest,
) tea.Cmd {
	ctx, cancel := context.WithTimeout(base, fetchTimeout)
	fetchStartedAt := time.Now()
	scope.Previous = previous
	return func() tea.Msg {
		defer cancel()
		mrs, errs := src.FetchAll(ctx, scope)
		return FetchResultMsg{MRs: mrs, Errors: errs, FetchStartedAt: fetchStartedAt}
	}
}

// fetchScope is the FetchOptions the fetch-scope settings ask for: which MRs
// beyond the configured sources a fetch lists.
func (m Model) fetchScope() mrsvc.FetchOptions {
	return mrsvc.FetchOptions{
		IncludeReviewerMRs: m.includeReviewerMRs,
		IncludeAssignedMRs: m.includeAssignedMRs,
	}
}

// makeResolveTeamCmd resolves team usernames (from type:user sources) to GitLab user IDs.
// Returns nil if there are no user-type sources (empty team is valid).
func makeResolveTeamCmd(base context.Context, src mrsvc.MergeRequestSource, cfg *config.Config) tea.Cmd {
	usernames := config.TeamUsernames(cfg.Sources)
	if len(usernames) == 0 {
		return nil
	}
	return func() tea.Msg {
		roster, err := src.ResolveUsers(base, usernames)
		if err != nil {
			return TeamResolvedMsg{Err: err}
		}
		resolvedByUsername := make(map[string]bool, len(roster))
		for _, u := range roster {
			resolvedByUsername[u.Username] = true
		}
		var invalid []string
		for _, name := range usernames {
			if !resolvedByUsername[name] {
				invalid = append(invalid, name)
			}
		}
		return TeamResolvedMsg{Roster: roster, InvalidUsernames: invalid}
	}
}

// startFetch builds a fetch Cmd and stores its cancel func in the model so
// that a subsequent 'q' press can abort an in-flight request. Any currently
// dirty MR (a local write not yet confirmed by a landed fetch) is forced
// stale so this fetch's phase-2 pass re-fetches it fresh rather than trusting
// a phase-1 updatedAt match (docs/adr/0005, "The write race that ungating
// creates").
func (m *Model) startFetch() tea.Cmd {
	ctx, cancel := context.WithTimeout(m.baseCtx, fetchTimeout)
	if m.fetchCancel != nil {
		m.fetchCancel()
	}
	m.fetchCancel = cancel
	m.fetchSeq++
	seq := m.fetchSeq
	src := m.src
	opts := m.fetchScope()
	mergedSince := m.loadMergedSince()
	previous := m.allMRs
	if !mergedSince.IsZero() && mergedSince.Equal(m.mergedSince) {
		previous = append(append([]domain.MergeRequest(nil), m.allMRs...), m.mergedMRs...)
	}
	forceStale := m.dirty.Keys()
	fetchStartedAt := time.Now()
	return func() tea.Msg {
		defer cancel()
		opts.Previous, opts.ForceStale, opts.MergedSince = previous, forceStale, mergedSince
		mrs, errs := src.FetchAll(ctx, opts)
		return FetchResultMsg{
			MRs: mrs, Errors: errs, FetchStartedAt: fetchStartedAt, Seq: seq, MergedSince: mergedSince,
		}
	}
}

// handleFetchResult lands a fetch result on the board: it clears the refreshing
// state, merges the snapshot against any local writes, and persists the cache.
func (m Model) handleFetchResult(msg FetchResultMsg) (tea.Model, tea.Cmd) {
	if msg.Seq != m.fetchSeq {
		// A newer fetch has superseded this one (see FetchResultMsg.Seq). Its
		// result is authoritative, so drop this landing — and leave
		// isRefreshing set, because that newer fetch is still in flight.
		m.logger.Debug("tui: dropping superseded fetch result",
			"seq", msg.Seq, "current", m.fetchSeq, "mrs", len(msg.MRs))
		return m, nil
	}
	m.state = stateBoard
	m.isRefreshing = false
	// A fetch that lists no MR at all, open or merged, and reports errors
	// failed as a whole: it says nothing about the board, so the previous open
	// MRs stay on screen and no dirty entry counts as confirmed by it. A
	// listing that returned any MR worked, and lands as usual.
	totalFailure := len(msg.MRs) == 0 && len(msg.Errors) > 0
	if !totalFailure {
		m.allMRs = m.dirty.Resolve(m.allMRs, domain.OpenMRs(msg.MRs), msg.FetchStartedAt)
	}
	m.errors = msg.Errors
	m.landMerged(msg)
	m.reviewerMRsInStore = hasReviewerSourceMR(m.allMRs)
	// Only a wholly clean fetch may overwrite the cache. A partial failure
	// yields a truncated board (a total one an empty listing), and persisting it would
	// destroy the last-known-good snapshot the next launch boots from
	// (docs/adr/0005, "Non-blocking refresh"). snapshotWrittenAt is left
	// untouched too, so the header keeps reporting the real cache age.
	if len(msg.Errors) == 0 {
		m.saveSnapshot()
	}
	m.logger.Info("tui: fetch result", "mrs", len(msg.MRs), "errors", len(msg.Errors))
	for _, e := range msg.Errors {
		m.logger.Warn("tui: fetch partial error", "error", e)
	}
	m.applyTheme()
	m.applyMRFilter()
	m.updateTicketKey()
	cmds := []tea.Cmd{
		m.makeTicketEnrichCmds(), m.makeTicketLinkCmds(), m.makeTicketDescriptionLinkCmds(),
		m.makeAutoAssignReviewersCmds(), m.makeApproverAnnounceCmds(),
	}
	if len(m.dirty) > 0 && !totalFailure {
		// Landing snapshot was stale relative to one or more local writes;
		// issue an immediate targeted refetch instead of waiting for the
		// next refresh tick (docs/adr/0005). After a total failure the next
		// tick retries instead, so a lasting outage does not refetch in a loop.
		m.isRefreshing = true
		cmds = append(cmds, m.startFetch())
	}
	return m, tea.Batch(cmds...)
}

// handleRefreshTick fires a background fetch on the refresh_interval cadence
// (docs/adr/0005, "Refresh cadence"). A tick whose gen no longer matches
// Model.refreshGen belongs to a schedule a manual refresh has since
// superseded; it is dropped without rescheduling, since the newer schedule
// installed by the manual refresh is already driving the cadence. Otherwise
// the next tick is always scheduled, but this tick's own MR fetch is skipped —
// not queued — when one is already in flight: fetchTimeout and the default
// interval are both 60s, so overlap is otherwise reachable. The sprint fetch
// is independent of the MR fetch's in-flight state and always fires: it is
// what lets sprintFetchCmd's own revalidation policy (not this caller) decide
// whether a given tick actually reaches JIRA.
func (m Model) handleRefreshTick(msg refreshTickMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.refreshGen {
		return m, nil
	}
	next := refreshTickCmd(m.refreshInterval, m.refreshGen)
	sprintCmd := m.sprintFetchCmd()
	if m.isRefreshing {
		return m, tea.Batch(next, sprintCmd)
	}
	m.isRefreshing = true
	return m, tea.Batch(next, sprintCmd, m.startFetch())
}

// Update handles all incoming messages, driving toast alert animation for every tick.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	result, cmd := m.coreUpdate(msg)
	rm := result.(Model)

	var alertCmd tea.Cmd
	rm.alerts, alertCmd = rm.alerts.Update(msg)

	return rm, tea.Batch(cmd, alertCmd)
}

// toast returns a Cmd that triggers a toast notification popup.
func (m Model) toast(def toast.AlertSpec, text string) tea.Cmd {
	return m.alerts.NewAlertCmd(def, text)
}

// toastMsg asks the root model to raise a toast. A widget that needs to
// notify the user emits it rather than owning a queue of its own — the alert
// queue is a single screen-wide resource the root model holds.
type toastMsg struct {
	spec toast.AlertSpec
	text string
}

func toastCmd(spec toast.AlertSpec, text string) tea.Cmd {
	return func() tea.Msg { return toastMsg{spec: spec, text: text} }
}

// coreUpdate is the main message dispatch logic.
func (m Model) coreUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.themeMode == themeModeAuto || m.themeMode == "" {
			m.hasDarkBg = msg.IsDark()
			m.applyTheme()
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.header.SetWidth(msg.Width)
		m.footer.SetWidth(msg.Width)
		m.helpModal.SetSize(msg.Width, msg.Height)
		m.resizeBoard()
		return m, nil

	case FetchResultMsg:
		return m.handleFetchResult(msg)

	case FetchErrMsg:
		m.isRefreshing = false
		m.state = stateError
		m.errMsg = msg.Err.Error()
		return m, nil

	case DetailFetchResultMsg:
		return m.handleDetailFetchResult(msg)

	case DiffFetchResultMsg:
		return m.handleDiffFetchResult(msg)

	case FileRenderResultMsg:
		updated, cmd := m.diffView.Update(msg)
		m.diffView = updated.(diffViewWidget) //nolint:forcetypeassert // diffViewWidget.Update always returns diffViewWidget
		return m, cmd

	case DiffViewClosedMsg:
		m.closeDiffView()
		return m, nil

	case SettingsAppliedMsg:
		return m.handleSettingsApplied(msg)

	case SettingsClosedMsg:
		m.overlay.closeOverlay()
		return m, nil

	case MembersLoadedMsg:
		return m.handleMembersLoaded(msg)

	case ReviewerEditorClosedMsg:
		m.overlay.closeOverlay()
		return m, nil

	case BatchReviewerEditorPreviewMsg:
		return m.handleBatchEditorPreview(msg)

	case BatchPreviewBackMsg:
		m.overlay.openOverlay(overlayKindReviewerEditor)
		return m, nil

	case BatchPreviewConfirmedMsg:
		return m.handleBatchPreviewConfirmed(msg)

	case ReviewersSavedMsg:
		return m.handleReviewersSaved(msg)

	case notifyRequestedMsg, NotifyResultMsg, approverAnnounceResultMsg:
		return m.handleNotificationResult(msg)

	case CommandResultMsg, CommandStartedMsg, commandRefreshResultMsg:
		return m.handleCommandMsg(msg)

	case updateCheckTickMsg, updateCheckResultMsg, selfUpdateRequestedMsg, selfUpdateResultMsg,
		selfUpdateSucceededMsg, dismissOverlayMsg, toastMsg, loadSettingsChangedMsg,
		runActionMsg, closeActionsMenuMsg, closeHelpMsg:
		return m.handleWidgetMsg(msg)

	case TicketIssueTypeMsg, SprintIssueKeysMsg, TicketDescriptionLinkResultMsg, TicketLinkResultMsg:
		return m.handleTicketResultMsg(msg)

	case TeamResolvedMsg:
		return m.handleTeamResolved(msg)

	case AutoAssignResultMsg, undraftRequestedMsg, UndraftResultMsg:
		return m.handleMRWriteResultMsg(msg)

	case tickMsg:
		return m, tickCmd()

	case refreshTickMsg:
		return m.handleRefreshTick(msg)

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	default:
		if m.state == stateLoading || m.isRefreshing {
			updated, cmd := m.sp.Update(msg)
			m.sp = updated.(spinnerWidget)
			return m, cmd
		}
	}
	return m, nil
}

// baseStack returns the derived context stack (bottom → top) excluding the
// help modal. It is computed from model state on every use, so the footer and
// help modal can never drift out of sync with the actual focus.
func (m Model) baseStack() []*Context {
	stack := []*Context{BaseCtx}
	if m.state != stateBoard {
		return stack
	}
	switch m.overlay.active() {
	case overlayKindDiffView:
		return append(stack, DiffViewCtx)
	case overlayKindSettings:
		return append(stack, SettingsCtx)
	case overlayKindReviewerEditor:
		if m.reviewerEditor != nil {
			return append(stack, m.reviewerEditor.Context())
		}
	case overlayKindBatchPreview:
		return append(stack, BatchPreviewCtx)
	case overlayKindConfirm:
		return append(stack, ConfirmCtx)
	case overlayKindNone:
	}
	if m.showDetail {
		return append(stack, DetailCtx)
	}
	if m.loadOpen {
		return append(stack, LoadCtx)
	}
	return append(stack, BoardCtx, m.customCommands.Context())
}

// contextStack is baseStack plus the context of the actions menu, the help
// modal or the quit dialog when one is open.
func (m Model) contextStack() []*Context {
	stack := m.baseStack()
	if m.actionsMenu != nil {
		stack = append(stack, ActionsMenuCtx)
	}
	if m.showHelp {
		stack = append(stack, m.helpModal.context())
	}
	if m.quitConfirm != nil {
		stack = append(stack, ConfirmCtx)
	}
	return stack
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// ctrl+c quits from anywhere, including under the help modal.
	if msg.String() == "ctrl+c" {
		return m.quit()
	}

	// The help modal owns all key input while open.
	if m.showHelp {
		var cmd tea.Cmd
		before := m.helpModal.tab
		m.helpModal, cmd = m.helpModal.Update(msg, m.baseStack())
		if before == helpTabNews && m.helpModal.tab != helpTabNews {
			m.markNewsSeen()
		}
		return m, cmd
	}

	// So does the quit dialog; any key but its own is ignored, q included.
	if m.quitConfirm != nil {
		switch m.quitConfirm.answer(msg) {
		case confirmAccepted:
			return m.quit()
		case confirmDeclined:
			m.quitConfirm = nil
		case confirmPending:
		}
		return m, nil
	}

	stack := m.baseStack()
	if m.actionsMenu != nil {
		stack = append(stack, ActionsMenuCtx)
	}
	top := stack[len(stack)-1]
	captures := top.ownsKeys()

	// Base-context keys apply unless shadowed by the top context or consumed
	// by a focused text input or dialog. q asks before quitting, from the board
	// and from every layer above it, the actions menu included; ctrl+c,
	// handled above, never asks.
	shadowed := top != BaseCtx && top.binds(msg.String())
	if DefaultBaseKeyMap.Quit.Match(msg) && !captures && !shadowed {
		m.quitConfirm = newQuitConfirmDialog(m.styles, m.confirmKeys)
		return m, nil
	}
	if !captures && !shadowed && DefaultBaseKeyMap.Help.Match(msg) {
		m.showHelp = true
		m.helpModal = m.helpModal.opened()
		return m, nil
	}

	// The actions menu answers to its own keys and to the direct key of each
	// row; nothing below it sees a key.
	if m.actionsMenu != nil {
		updated, cmd := m.actionsMenu.Update(msg)
		m.actionsMenu = updated.(*actionsMenu) //nolint:forcetypeassert // actionsMenu.Update always returns *actionsMenu
		return m, cmd
	}

	// A key whose action is turned off explains why instead of doing nothing.
	// This is the one place it is handled; widgets never see such a key as
	// a silent no-op.
	if a, why, off := unavailableAction(stack, msg.String()); off {
		return m, m.toast(toast.InfoAlert, unavailableText(a, why))
	}

	if m.state != stateBoard {
		return m, nil
	}

	switch m.overlay.active() {
	case overlayKindSettings:
		updated, cmd := m.settings.Update(msg)
		m.settings = updated.(settingsWidget)
		return m, cmd
	case overlayKindReviewerEditor:
		if m.reviewerEditor != nil {
			updated, cmd := m.reviewerEditor.Update(msg)
			m.reviewerEditor = updated.(*reviewerEditorWidget)
			return m, cmd
		}
	case overlayKindBatchPreview:
		if m.batchPreview != nil {
			updated, cmd := m.batchPreview.Update(msg)
			m.batchPreview = updated.(*batchPreviewWidget)
			return m, cmd
		}
	case overlayKindConfirm:
		if m.confirm != nil {
			_, cmd := m.confirm.Update(msg)
			return m, cmd
		}
	case overlayKindDiffView:
		updated, cmd := m.diffView.Update(msg)
		m.diffView = updated.(diffViewWidget) //nolint:forcetypeassert // diffViewWidget.Update always returns diffViewWidget
		return m, cmd
	}

	if m.showDetail {
		return m.handleKeyDetail(msg)
	}
	if m.loadOpen {
		return m.handleKeyLoad(msg)
	}
	return m.handleKeyBoard(msg)
}

// openActionsMenu opens the actions menu on the selected MR, listing what the
// layer below it can do to that MR. Without a selected MR there is nothing to
// act on and nothing opens.
func (m Model) openActionsMenu() (tea.Model, tea.Cmd) {
	return m.requireFocusedMR("actions menu", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
		m.actionsMenu = newActionsMenu(
			m.styles, DefaultActionsMenuKeyMap, fmt.Sprintf("Actions · !%d", mr.IID), menuRows(m.baseStack()),
		)
		return m, nil
	})
}

// runAction runs an action on behalf of a panel that lists actions: the actions
// menu or the help's Keys tab. It closes both and dispatches the action's own
// key to the layer they were opened from, exactly as if the user had pressed it
// there, so the action runs its one implementation, and an action that is
// turned off answers with its reason like any other key press.
func (m Model) runAction(msg runActionMsg) (tea.Model, tea.Cmd) {
	m.actionsMenu = nil
	m.showHelp = false
	return m.handleKey(keyPressFor(msg.key))
}

// quit cancels any in-flight fetch and ends the program.
func (m Model) quit() (tea.Model, tea.Cmd) {
	if m.fetchCancel != nil {
		m.fetchCancel()
	}
	return m, tea.Quit
}

// requireFocusedMR is the single guard for every keybinding that needs the
// board's currently focused MR. When no MR is focused (e.g. an empty column)
// it logs at Debug and no-ops instead of calling fn — the same shape as the
// fix in 367c8bf ("launching command on empty column"), now shared by every
// handler that needs it instead of re-derived per call site.
func (m Model) requireFocusedMR(
	action string, fn func(mr *domain.MergeRequest) (tea.Model, tea.Cmd),
) (tea.Model, tea.Cmd) {
	mr := m.focusedMR()
	if mr == nil {
		m.logger.Debug("tui: action requires a focused MR but none is focused", "action", action)
		return m, nil
	}
	return fn(mr)
}

// handleKeyDetail handles keys while the detail panel owns focus.
func (m Model) handleKeyDetail(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.detailKeys.Actions.Match(msg):
		return m.openActionsMenu()
	case m.detailKeys.TicketOnly.Match(msg):
		return m.toggleTicketFilter()
	case m.detailKeys.AuthorOnly.Match(msg):
		return m.toggleAuthorFilter()
	case m.detailKeys.Close.Match(msg):
		m.closeDetail()
		return m, nil
	case m.detailKeys.ScrollUp.Match(msg):
		m.detail.ScrollUp()
	case m.detailKeys.ScrollDown.Match(msg):
		m.detail.ScrollDown()
	case m.detailKeys.Open.Match(msg):
		return m.requireFocusedMR("open", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, openBrowser(mr.WebURL)
		})
	case m.detailKeys.CopyURL.Match(msg):
		return m.requireFocusedMR("copy URL", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, copyURLCmd(mr.WebURL)
		})
	case m.detailKeys.Diff.Match(msg):
		return m.requireFocusedMR("diff", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, m.openDiffView(mr)
		})
	}
	return m, nil
}

// manualRefresh fetches now and restarts the refresh cadence.
func (m Model) manualRefresh() (tea.Model, tea.Cmd) {
	if m.showDetail {
		m.closeDetail()
	}
	// Bump refreshGen so any auto-refresh tick already scheduled under the
	// old generation is dropped on arrival instead of firing early, then
	// install a fresh schedule — this is what "manual refresh resets the
	// timer" means (docs/adr/0005, "Refresh cadence").
	m.refreshGen++
	resetTimer := refreshTickCmd(m.refreshInterval, m.refreshGen)
	sprintCmd := m.sprintFetchCmd()
	if m.isRefreshing {
		// A fetch is already in flight. Starting a second one would cancel
		// it (startFetch cancels the previous context) and land a degraded
		// partial result, so skip — not queue — this fetch, the same rule
		// handleRefreshTick applies. The cadence is still reset above. The
		// sprint fetch is independent of the MR fetch's cancellation, so it
		// still runs.
		return m, tea.Batch(resetTimer, sprintCmd)
	}
	if len(m.allMRs) > 0 {
		m.isRefreshing = true
		return m, tea.Batch(m.sp.Init(), resetTimer, m.startFetch(), sprintCmd)
	}
	m.state = stateLoading
	return m, tea.Batch(m.sp.Init(), resetTimer, m.startFetch(), sprintCmd)
}

// toggleView flips My View: the board switches to the current user's point of
// view (lanes, docs/adr/0017) and the load view narrows to what concerns them.
func (m *Model) toggleView() {
	if m.viewMode == domain.ViewMine {
		m.viewMode = domain.ViewAll
	} else {
		m.viewMode = domain.ViewMine
	}
	m.applyMRFilter()
	m.saveState()
}

func (m Model) toggleTicketFilter() (tea.Model, tea.Cmd) {
	cmd := m.toggleMRFilter(&m.filteredTicket, func(mr *domain.MergeRequest) string {
		return m.keyMatcher.ExtractFromTitle(mr.Title)
	}, "This MR has no Jira ID")
	return m, cmd
}

func (m Model) toggleAuthorFilter() (tea.Model, tea.Cmd) {
	cmd := m.toggleMRFilter(&m.filteredAuthor, func(mr *domain.MergeRequest) string {
		return mr.AuthorUsername()
	}, "This MR has no author")
	return m, cmd
}

func (m *Model) toggleMRFilter(
	active *string, valueFromMR func(*domain.MergeRequest) string, missingValue string,
) tea.Cmd {
	if *active != "" {
		*active = ""
	} else {
		mr := m.focusedMR()
		if m.showDetail {
			mr = m.detail.mr
		}
		if mr == nil {
			return nil
		}
		value := valueFromMR(mr)
		if value == "" {
			return m.toast(toast.InfoAlert, missingValue)
		}
		*active = value
	}
	m.applyMRFilter()
	m.updateTicketKey()
	return nil
}

// handleKeyBoard handles keys while the kanban board owns focus.
func (m Model) handleKeyBoard(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Custom commands sit above BoardCtx in the stack (see baseStack), so a
	// match here takes priority over the static board bindings below.
	if cmd, ok := m.customCommands.Resolve(msg); ok {
		return m.requireFocusedMR(cmd.Name, func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			if cmd.Detach {
				return m, m.detachedCommandCmd(*mr, cmd)
			}
			return m, m.execCommandCmd(*mr, cmd)
		})
	}
	switch {
	case m.keys.Actions.Match(msg):
		return m.openActionsMenu()
	case m.keys.Up.Match(msg):
		m.board.MoveUp()
		m.updateTicketKey()
	case m.keys.Down.Match(msg):
		m.board.MoveDown()
		m.updateTicketKey()
	case m.keys.Left.Match(msg):
		m.board.MoveLeft()
		m.updateTicketKey()
	case m.keys.Right.Match(msg):
		m.board.MoveRight()
		m.updateTicketKey()
	case m.keys.Refresh.Match(msg):
		return m.manualRefresh()
	case m.keys.Sort.Match(msg):
		m.sortField, m.sortDesc = advanceSort(m.sortField, m.sortDesc)
		m.header.SetSort(sortLabel(m.sortField, m.sortDesc))
		m.applyMRFilter()
		m.saveState()
	case m.keys.Sprint.Match(msg):
		m.sprintFilterActive = !m.sprintFilterActive
		m.applyMRFilter()
		m.saveState()
	case m.keys.ToggleView.Match(msg):
		m.toggleView()
	case m.keys.Load.Match(msg):
		cmd := m.openLoad()
		return m, cmd
	case m.keys.Open.Match(msg):
		return m.requireFocusedMR("open", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, openBrowser(mr.WebURL)
		})
	case m.keys.CopyURL.Match(msg):
		return m.requireFocusedMR("copy URL", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, copyURLCmd(mr.WebURL)
		})
	case m.keys.Detail.Match(msg):
		return m.requireFocusedMR("detail", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			m.openDetail(mr)
			return m, m.fetchDetailCmd(mr)
		})
	case m.keys.Settings.Match(msg):
		m.openSettings(tabGeneral)
		return m, nil
	case m.keys.Filter.Match(msg):
		m.openSettings(tabFilters)
		return m, nil
	case m.keys.TicketOnly.Match(msg):
		return m.toggleTicketFilter()
	case m.keys.AuthorOnly.Match(msg):
		return m.toggleAuthorFilter()
	case m.keys.Reviewers.Match(msg):
		return m.requireFocusedMR("reviewers", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			siblings := m.SiblingMRs(m.keyMatcher.ExtractFromTitle(mr.Title))
			m.reviewerEditor = newReviewerEditorWidget(
				m.baseCtx, *mr, siblings, m.styles, m.reviewerEditorKeys, m.src, m.teamRoster, m.keyMatcher,
			)
			m.overlay.openOverlay(overlayKindReviewerEditor)
			return m, nil
		})
	case m.keys.Diff.Match(msg):
		return m.requireFocusedMR("diff", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			return m, m.openDiffView(mr)
		})
	case m.keys.Notify.Match(msg):
		return m.requireFocusedMR("notify", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			if m.notifier == nil {
				return m, nil
			}
			m.confirm = newNotifyConfirmDialog(*mr, m.styles, m.confirmKeys)
			m.overlay.openOverlay(overlayKindConfirm)
			return m, nil
		})
	case m.keys.OpenTicket.Match(msg):
		return m.requireFocusedMR("open-ticket", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			if url := domain.JiraIssueURL(m.ticketBaseURL, m.keyMatcher.ExtractFromTitle(mr.Title)); url != "" {
				return m, openBrowser(url)
			}
			return m, nil
		})
	case m.keys.Update.Match(msg):
		m.confirm = m.versionw.confirmDialog(m.confirmKeys)
		m.overlay.openOverlay(overlayKindConfirm)
		return m, nil
	case m.keys.Undraft.Match(msg):
		return m.requireFocusedMR("undraft", func(mr *domain.MergeRequest) (tea.Model, tea.Cmd) {
			if mr.Phase != domain.PhaseDraft {
				return m, nil
			}
			m.confirm = newUndraftConfirmDialog(*mr, m.styles, m.confirmKeys)
			m.overlay.openOverlay(overlayKindConfirm)
			return m, nil
		})
	}
	return m, nil
}

func (m *Model) openDetail(mr *domain.MergeRequest) {
	m.showDetail = true
	m.board.SetActive(false)
	m.loadView.SetFocused(false)
	m.detail.SetMR(mr)
	m.resizeBoard()
}

func (m *Model) closeDetail() {
	m.showDetail = false
	m.board.SetActive(true)
	m.loadView.SetFocused(true)
	m.resizeBoard()
}

// openDiffView switches focus to the diff view and returns the Cmd that
// fetches the initial MRDiff.
func (m *Model) openDiffView(mr *domain.MergeRequest) tea.Cmd {
	m.overlay.openOverlay(overlayKindDiffView)
	m.diffView.SetMR(mr)
	bodyH := m.height - chromeHeight
	m.diffView.SetSize(m.width, bodyH)
	m.header.SetTitle(fmt.Sprintf("diff !%d – %s", mr.IID, mr.Title))
	m.header.SetStats("loading…")
	return m.diffView.fetchDiffCmd(mr)
}

func (m *Model) closeDiffView() {
	m.overlay.closeOverlay()
	m.header.SetTitle("mrboard")
	m.header.SetStats("")
}

func (m Model) renderDiffScreen() string {
	headerStr := m.header.render()
	footerStr := m.footer.render(m.contextStack())
	bodyH := m.height - chromeHeight
	m.diffView.SetSize(m.width, bodyH)
	body := m.diffView.render()
	return headerStr + "\n" + body + "\n" + footerStr
}

func (m *Model) openSettings(initialTab settingsTab) {
	themes, err := AllThemeNames()
	if err != nil {
		m.logger.Error("theme: list theme names", "err", err)
		themes = []string{m.themeName}
	}
	authors, reviewers := BuildAuthorsReviewers(m.allMRs)
	tickets, ticketNoneCount := BuildTicketKeys(m.allMRs, m.keyMatcher)
	viewState := filterViewWidget{
		myMRsOnly:   m.viewMode == domain.ViewMine,
		myMRsAvail:  m.keys.ToggleView.Enabled(),
		sprint:      m.sprintFilterActive,
		sprintAvail: m.keys.Sprint.Enabled(),
	}
	m.settings = newSettingsWidget(
		themes,
		authors, reviewers,
		tickets, ticketNoneCount,
		m.userMap,
		m.filter,
		viewState,
		fetchScopeSettings{reviewerMRs: m.includeReviewerMRs, assignedMRs: m.includeAssignedMRs},
		m.sortField,
		m.sortDesc,
		m.themeName, m.themeMode,
		m.styles,
		m.settingsKeys,
		initialTab,
	)
	m.settings.SetSize(m.width, m.height)
	m.overlay.openOverlay(overlayKindSettings)
}

// handleSettingsApplied applies all live changes from the settings panel.
func (m Model) handleSettingsApplied(msg SettingsAppliedMsg) (tea.Model, tea.Cmd) {
	m.filter = msg.Filter

	m.viewMode = domain.ViewAll
	if msg.ViewMine && m.keys.ToggleView.Enabled() {
		m.viewMode = domain.ViewMine
	}
	m.sprintFilterActive = msg.SprintFilter && m.keys.Sprint.Enabled()

	// Assigned MRs are not told apart once fetched, so changing their scope either
	// way needs a fetch to add or drop them.
	fetchNeeded := (msg.IncludeReviewerMRs && !m.includeReviewerMRs && !m.reviewerMRsInStore) ||
		msg.IncludeAssignedMRs != m.includeAssignedMRs
	m.includeReviewerMRs = msg.IncludeReviewerMRs
	m.includeAssignedMRs = msg.IncludeAssignedMRs

	sortChanged := m.sortField.stateKey() != msg.SortField || m.sortDesc != msg.SortDesc
	m.sortField = sortFieldFromState(msg.SortField)
	m.sortDesc = msg.SortDesc
	if sortChanged {
		m.header.SetSort(sortLabel(m.sortField, m.sortDesc))
	}

	themeChanged := m.themeName != msg.ThemeName || m.themeMode != msg.ThemeMode
	if themeChanged {
		m.themeName = msg.ThemeName
		m.themeMode = msg.ThemeMode
		switch msg.ThemeMode {
		case themeModeDark:
			m.hasDarkBg = true
		case themeModeLight:
			m.hasDarkBg = false
		}
		m.theme = LoadThemeByName(msg.ThemeName)
		m.applyTheme()
	}

	m.applyMRFilter()
	m.saveState()

	if fetchNeeded {
		m.isRefreshing = true
		return m, tea.Batch(m.sp.Init(), m.startFetch())
	}
	return m, nil
}

func (m *Model) resizeBoard() {
	if m.showDetail {
		detailW := m.width * detailWidthRatio / detailWidthDivisor
		boardW := m.width - detailW
		m.board.SetSize(boardW, m.height-chromeHeight)
		m.loadView.SetSize(boardW, m.height-chromeHeight)
		m.detail.SetSize(detailW, m.height-chromeHeight)
	} else {
		m.board.SetSize(m.width, m.height-chromeHeight)
		m.loadView.SetSize(m.width, m.height-chromeHeight)
	}
	if m.overlay.isDiffView() {
		m.diffView.SetSize(m.width, m.height-chromeHeight)
	}
	if m.overlay.isSettings() {
		m.settings.SetSize(m.width, m.height)
	}
}

func (m Model) fetchDetailCmd(mr *domain.MergeRequest) tea.Cmd {
	src := m.src
	base := m.baseCtx
	projectID := int64(mr.ProjectID)
	mrIID := int64(mr.IID)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, fetchTimeout)
		defer cancel()
		desc, threads, err := src.GetDetail(ctx, projectID, mrIID)
		return DetailFetchResultMsg{
			ProjectID:   int(projectID),
			MRIID:       int(mrIID),
			Description: desc,
			Threads:     threads,
			Err:         err,
		}
	}
}

func (m Model) notifyCmd(mr *domain.MergeRequest) tea.Cmd {
	notifier := m.notifier
	base := m.baseCtx
	snapshot := *mr
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, fetchTimeout)
		defer cancel()
		return NotifyResultMsg{Err: notifier.Notify(ctx, snapshot)}
	}
}

func (m Model) handleNotifyResult(msg NotifyResultMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		m.logger.Error("tui: notification failed", "err", msg.Err)
		m.errors = append(m.errors, fmt.Errorf("notify: %w", msg.Err))
		return m, m.toast(toast.ErrorAlert, "Notify failed")
	}
	m.logger.Info("tui: notification delivered")
	return m, m.toast(toast.InfoAlert, "Teams notified ✓")
}

// execCommandCmd resolves cmd's argv against mr and returns a Cmd that
// suspends mrboard, runs cmd.Binary via tea.ExecProcess, and resumes mrboard
// on exit (docs/adr/0004-external-command-launcher.md). Argv resolution
// failure is reported through the same CommandResultMsg as a run failure,
// keeping a single outcome handler for the whole invocation.
func (m Model) execCommandCmd(mr domain.MergeRequest, cmd config.Command) tea.Cmd {
	argv, err := BuildCommandArgv(mr, cmd)
	if err != nil {
		m.logger.Debug("tui: configured command argv resolution failed",
			"command", cmd.Name, "binary", cmd.Binary, "err", err)
		return func() tea.Msg { return CommandResultMsg{CommandName: cmd.Name, Err: err} }
	}
	m.logger.Debug("tui: executing configured command",
		"command", cmd.Name, "binary", cmd.Binary, "args", argv, "mr_iid", mr.IID)
	//nolint:gosec // G204: cmd.Binary is an admin-configured mrboard.toml entry, not attacker input;
	// no shell is involved, so there is no injection surface beyond running the configured binary itself.
	execCmd := exec.Command(cmd.Binary, argv...)
	return execForeground(execCmd, foregroundResult(cmd.Name, mr.Key()))
}

// foregroundResult builds the exit callback of a foreground command run on the
// MR keyed key: its CommandResultMsg names that MR so the handler refreshes it.
func foregroundResult(name string, key domain.MRKey) tea.ExecCallback {
	return func(err error) tea.Msg {
		return CommandResultMsg{CommandName: name, Err: err, Stderr: outputTail(err), MR: key}
	}
}

// handleWidgetMsg serves the messages a child widget owns or raises: the
// version widget's own flow, plus the two screen-wide resources only the root
// model holds — the overlay router and the toast queue.
func (m Model) handleWidgetMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case dismissOverlayMsg:
		m.overlay.closeOverlay()
		return m, nil
	case runActionMsg:
		return m.runAction(msg)
	case closeActionsMenuMsg:
		m.actionsMenu = nil
		return m, nil
	case closeHelpMsg:
		m.showHelp = false
		if m.helpModal.tab == helpTabNews {
			m.markNewsSeen()
		}
		return m, nil
	case toastMsg:
		return m, m.toast(msg.spec, msg.text)
	case loadSettingsChangedMsg:
		m.saveState()
		return m, nil
	case selfUpdateSucceededMsg:
		m.exitMessage = msg.message
		return m, tea.Quit
	case updateCheckTickMsg, updateCheckResultMsg, selfUpdateRequestedMsg, selfUpdateResultMsg:
		_, cmd := m.versionw.Update(msg)
		return m, cmd
	}
	return m, nil
}

// handleCommandResult reports a configured command's outcome. Success shows no
// toast — for a foreground command the resumed, redrawn board is itself the
// success signal; a detached one already toasted "launched". A foreground
// command's MR is refetched on any exit, success or failure, since a tool can
// change the MR and still exit non-zero (docs/adr/0004, "Refresh on return").
func (m Model) handleCommandResult(msg CommandResultMsg) (tea.Model, tea.Cmd) {
	var refresh tea.Cmd
	if msg.MR != (domain.MRKey{}) {
		refresh = m.refreshMRCmd(msg.MR)
	}
	if msg.Err != nil {
		m.logger.Error("tui: command failed", "command", msg.CommandName, "err", msg.Err, "stderr", msg.Stderr)
		text := fmt.Sprintf("%s failed: %s", msg.CommandName, msg.Err)
		if msg.Stderr != "" {
			text += ": " + msg.Stderr
		}
		return m, tea.Batch(m.toast(toast.ErrorAlert, text), refresh)
	}
	return m, refresh
}

// handleCommandMsg routes the outcomes of a configured command run.
func (m Model) handleCommandMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case CommandStartedMsg:
		return m.handleCommandStarted(msg)
	case CommandResultMsg:
		return m.handleCommandResult(msg)
	case commandRefreshResultMsg:
		return m.handleCommandRefresh(msg)
	}
	return m, nil
}

// refreshMRCmd fetches the single MR keyed key, with no spinner: the refresh
// is silent unless it fails.
func (m Model) refreshMRCmd(key domain.MRKey) tea.Cmd {
	src, base := m.src, m.baseCtx
	startedAt := time.Now()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, fetchTimeout)
		defer cancel()
		mr, err := src.FetchMR(ctx, int64(key.ProjectID), int64(key.IID))
		return commandRefreshResultMsg{Key: key, MR: mr, Err: err, FetchStartedAt: startedAt}
	}
}

// handleCommandRefresh lands a single-MR refetch on the board. A failure is
// toasted and leaves the card as it was. A result older than a local write to
// the MR is dropped, as a stale landing is (docs/adr/0005). Otherwise the
// card is replaced in place, or dropped from the open board once the MR is
// merged, and the MR is marked dirty at the fetch's start so a full fetch
// started earlier cannot land its older copy over this one. Focus, scroll and
// filters survive: applyMRFilter keeps focus by MRKey.
func (m Model) handleCommandRefresh(msg commandRefreshResultMsg) (tea.Model, tea.Cmd) {
	mrRef := fmt.Sprintf("!%d", msg.Key.IID)
	if msg.Err != nil {
		m.logger.Warn("tui: MR refresh after command failed",
			"project_id", msg.Key.ProjectID, "mr_iid", msg.Key.IID, "err", msg.Err)
		return m, m.toast(toast.ErrorAlert, fmt.Sprintf("Refresh %s failed: %s", mrRef, msg.Err))
	}
	if writeAt, dirty := m.dirty[msg.Key]; dirty && msg.FetchStartedAt.Before(writeAt) {
		m.logger.Debug("tui: dropping MR refresh older than a local write",
			"project_id", msg.Key.ProjectID, "mr_iid", msg.Key.IID)
		return m, nil
	}
	idx := slices.IndexFunc(m.allMRs, func(mr domain.MergeRequest) bool { return mr.Key() == msg.Key })
	if idx < 0 {
		m.logger.Debug("tui: refreshed MR is no longer on the board",
			"project_id", msg.Key.ProjectID, "mr_iid", msg.Key.IID)
		return m, nil
	}
	if msg.MR.Merged() {
		m.allMRs = slices.Delete(slices.Clone(m.allMRs), idx, idx+1)
	} else {
		m.allMRs[idx] = keepDiffStats(m.allMRs[idx], msg.MR)
	}
	m.dirty.Mark(msg.Key, msg.FetchStartedAt)
	m.applyMRFilter()
	m.updateTicketKey()
	m.logger.Info("tui: refreshed MR after command",
		"project_id", msg.Key.ProjectID, "mr_iid", msg.Key.IID, "merged", msg.MR.Merged())
	return m, nil
}

// handleCommandStarted toasts that a detached command is running and starts
// waiting for its exit off the UI goroutine.
func (m Model) handleCommandStarted(msg CommandStartedMsg) (tea.Model, tea.Cmd) {
	m.logger.Info("tui: detached command launched", "command", msg.CommandName)
	return m, tea.Batch(m.toast(toast.InfoAlert, msg.CommandName+" launched"), msg.wait)
}

// updateTicketKey enables or disables the ticket key based on whether the
// focused MR has a detectable ticket ID and ticketBaseURL is configured, and
// syncs m.selected to match. Call after any navigation that may change the
// focused card.
func (m *Model) updateTicketKey() {
	mr := m.board.FocusedMR()
	if mr != nil {
		m.selected = mr.Key()
	}
	ticketID := ""
	if mr != nil {
		ticketID = m.keyMatcher.ExtractFromTitle(mr.Title)
	}
	settleTicketKey(&m.keys.OpenTicket, m.ticketBaseURL, mr, ticketID)
}

// View renders the full screen. Only the root model sets AltScreen.
func (m Model) View() tea.View {
	content := m.alerts.Render(m.renderContent())
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func (m Model) renderContent() string {
	screen := m.renderScreen()
	if m.actionsMenu != nil {
		screen = m.renderWithOverlay(screen, m.actionsMenu.render())
	}
	if m.showHelp {
		screen = m.renderWithOverlay(screen, m.helpModal.render(m.baseStack()))
	}
	if m.quitConfirm != nil {
		screen = m.renderWithOverlay(screen, m.quitConfirm.render())
	}
	return screen
}

func (m Model) renderScreen() string {
	switch m.state {
	case stateLoading:
		msg := m.sp.spinner.View() + " Loading…"
		return lip.Place(m.width, m.height, lip.Center, lip.Center, msg)

	case stateError:
		body := m.styles.ErrorMsg.Render("Error: "+m.errMsg) + "\n\nPress q to quit."
		return lip.Place(m.width, m.height, lip.Center, lip.Center, body)

	case stateBoard:
		if m.overlay.isDiffView() {
			return m.renderDiffScreen()
		}
		board := m.renderBoard()
		switch m.overlay.active() {
		case overlayKindSettings:
			return m.renderWithOverlay(board, m.settings.render())
		case overlayKindReviewerEditor:
			if m.reviewerEditor != nil {
				return m.renderWithOverlay(board, m.reviewerEditor.render())
			}
		case overlayKindBatchPreview:
			if m.batchPreview != nil {
				return m.renderWithOverlay(board, m.batchPreview.render())
			}
		case overlayKindConfirm:
			if m.confirm != nil {
				return m.renderWithOverlay(board, m.confirm.render())
			}
		}
		return board
	}
	return ""
}

func (m Model) renderBoard() string {
	m.header.SetSnapshotAge(m.snapshotWrittenAt, m.isRefreshing, m.sp.spinner.View())
	headerStr := m.header.render()
	footerStr := m.footer.render(m.contextStack())
	boardH := m.height - chromeHeight

	boardStr := m.board.render()
	if m.loadOpen {
		headerStr = m.loadHeader().render()
		boardStr = m.loadView.render()
	}
	if boardH > 0 {
		lines := strings.SplitN(boardStr, "\n", boardH+2) //nolint:mnd
		if len(lines) > boardH {
			lines = lines[:boardH]
		}
		boardStr = strings.Join(lines, "\n")
		boardStr = lip.NewStyle().Height(boardH).Render(boardStr)
	}

	var contentStr string
	if m.showDetail {
		detailStr := m.detail.render()
		if boardH > 0 {
			dLines := strings.SplitN(detailStr, "\n", boardH+2) //nolint:mnd
			if len(dLines) > boardH {
				dLines = dLines[:boardH]
			}
			detailStr = strings.Join(dLines, "\n")
			detailStr = lip.NewStyle().Height(boardH).Render(detailStr)
		}
		contentStr = joinHorizontalTop(boardStr, detailStr)
	} else {
		contentStr = boardStr
	}

	var errLines string
	for _, e := range m.errors {
		errLines += "\n" + m.styles.ErrorMsg.Render("⚠ "+e.Error())
	}

	return headerStr + "\n" + contentStr + errLines + "\n" + footerStr
}

// renderWithOverlay composites popup centered over the board background.
func (m Model) renderWithOverlay(board, popup string) string {
	bg := lip.Place(m.width, m.height, lip.Left, lip.Top, board)
	popupW := lip.Width(popup)
	popupH := lip.Height(popup)
	x := (m.width - popupW) / 2  //nolint:mnd
	y := (m.height - popupH) / 2 //nolint:mnd
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	bgLayer := lip.NewLayer(bg)
	popupLayer := lip.NewLayer(popup).X(x).Y(y).Z(1)
	return lip.NewCompositor(bgLayer, popupLayer).Render()
}

// handleMembersLoaded forwards the members list to the reviewer editor if it is open.
func (m Model) handleMembersLoaded(msg MembersLoadedMsg) (tea.Model, tea.Cmd) {
	if m.reviewerEditor != nil {
		m.reviewerEditor.SetMembers(msg.Members, msg.Err)
	}
	return m, nil
}

// handleReviewersSaved closes the editor, updates the MR in-place, and fires a
// Teams notification automatically when a notifier is configured and the write
// changed the approver set (plain reviewer edits do not notify).
func (m Model) handleReviewersSaved(msg ReviewersSavedMsg) (tea.Model, tea.Cmd) {
	m.overlay.closeOverlay()
	if msg.Err != nil {
		m.logger.Error("tui: reviewers save failed", "err", msg.Err)
		m.errors = append(m.errors, msg.Err)
		return m, m.toast(toast.ErrorAlert, "Save failed")
	}
	updatedMR := msg.MR
	var approversBefore []string
	for i, mr := range m.allMRs {
		if mr.ProjectID == updatedMR.ProjectID && mr.IID == updatedMR.IID {
			approversBefore = mr.Approvers
			updatedMR = keepDiffStats(mr, updatedMR)
			m.allMRs[i] = updatedMR
			break
		}
	}
	m.dirty.Mark(updatedMR.Key(), time.Now())
	m.applyMRFilter()
	m.updateTicketKey()

	cmds := []tea.Cmd{m.toast(toast.InfoAlert, "Reviewers saved")}
	// Only ping Teams when the approver set actually changed — a plain reviewer
	// reassignment is not notification-worthy.
	switch {
	case m.announcingApprovers() && msg.ApproversChanged:
		cmds = append(cmds, m.announceEditedApprovers(updatedMR, approversBefore))
	case m.notifier != nil && msg.ApproversChanged:
		cmds = append(cmds, m.notifyCmd(&updatedMR))
	}
	return m, tea.Batch(cmds...)
}

// handleTeamResolved caches the resolved team roster and surfaces any feedback.
func (m Model) handleTeamResolved(msg TeamResolvedMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		m.logger.Error("tui: team resolution failed", "err", msg.Err)
		return m, m.toast(toast.ErrorAlert, "Team resolution failed: "+msg.Err.Error())
	}
	m.teamRoster = msg.Roster
	m.logger.Info("tui: team resolved", "count", len(msg.Roster), "invalid", len(msg.InvalidUsernames))
	if len(msg.InvalidUsernames) > 0 {
		m.logger.Warn("tui: team: unknown usernames", "usernames", msg.InvalidUsernames)
		return m, m.toast(toast.WarnAlert, "Unknown team members: "+strings.Join(msg.InvalidUsernames, ", "))
	}
	return m, nil
}

// handleTicketResultMsg groups the four ticket-tracker background-result
// message types under one coreUpdate case, keeping that switch's cyclomatic
// complexity down.
func (m Model) handleTicketResultMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case TicketIssueTypeMsg:
		return m.handleTicketIssueType(msg)
	case SprintIssueKeysMsg:
		return m.handleSprintIssueKeys(msg)
	case TicketDescriptionLinkResultMsg:
		return m.handleTicketDescriptionLinkResult(msg)
	case TicketLinkResultMsg:
		return m.handleTicketLinkResult(msg)
	default:
		return m, nil
	}
}

// handleTicketIssueType stores a freshly fetched issue type on the matching MR(s).
func (m Model) handleTicketIssueType(msg TicketIssueTypeMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		m.logger.Warn("tui: ticket fetch failed", "key", msg.IssueKey, "err", msg.Err)
		return m, nil
	}
	for i := range m.allMRs {
		if m.keyMatcher.ExtractFromTitle(m.allMRs[i].Title) == msg.IssueKey {
			m.allMRs[i].IssueType = msg.IssueType
		}
	}
	m.applyMRFilter()
	return m, nil
}

// sameSprintDates returns next with the dates of prev wherever they are the
// same instant: an instant read back at another offset is the same sprint,
// and must not move the load view's start day (ticketsvc.Sprint.StartDay is
// midnight in the start's own location). next is copied, never mutated.
func sameSprintDates(prev, next *ticketsvc.Sprint) *ticketsvc.Sprint {
	if prev == nil || next == nil {
		return next
	}
	s := *next
	if s.Start.Equal(prev.Start) {
		s.Start = prev.Start
	}
	if s.End.Equal(prev.End) {
		s.End = prev.End
	}
	return &s
}

// handleSprintIssueKeys stores the active sprint key set and re-applies the filter.
func (m Model) handleSprintIssueKeys(msg SprintIssueKeysMsg) (tea.Model, tea.Cmd) {
	m.sprintRead = true
	m.sprintErr = msg.Err
	m.sprintMissing = false
	if msg.Err != nil {
		m.logger.Warn("tui: sprint fetch failed", "err", msg.Err)
		m.refreshLoad()
		return m, m.toast(toast.WarnAlert, "Sprint refresh failed, showing last known sprint")
	}
	if msg.Sprint == nil && m.sprint != nil && m.sprint.End.After(time.Now()) {
		// A read that finds no sprint while one is shown and not yet over keeps
		// it, so the load view keeps its rows and notes the miss; a sprint past
		// its end gives way to the read.
		m.logger.Warn("tui: sprint read returned no active sprint, keeping the last known one")
		m.sprintMissing = true
		m.refreshLoad()
		return m, m.toast(toast.WarnAlert, "No active sprint found, showing last known sprint")
	}
	m.sprint = sameSprintDates(m.sprint, msg.Sprint)
	loadCmd := m.syncLoadSprint()
	if len(msg.Keys) == 0 {
		// No active sprint; sprintIssueKeys is nil so the filter stays inert.
		m.sprintIssueKeys = nil
		m.applyMRFilter()
		m.refreshLoad()
		return m, loadCmd
	}
	m.sprintIssueKeys = make(map[string]bool, len(msg.Keys))
	for _, k := range msg.Keys {
		m.sprintIssueKeys[k] = true
	}
	m.applyMRFilter()
	return m, loadCmd
}

func (m Model) handleDetailFetchResult(msg DetailFetchResultMsg) (tea.Model, tea.Cmd) {
	if m.showDetail && m.detail.mr != nil &&
		m.detail.mr.ProjectID == msg.ProjectID && m.detail.mr.IID == msg.MRIID {
		if msg.Err == nil {
			m.detail.mr.Description = msg.Description
			m.detail.SetThreads(msg.Threads)
		} else {
			m.detail.loading = false
		}
	}
	return m, nil
}

func (m Model) handleBatchEditorPreview(msg BatchReviewerEditorPreviewMsg) (tea.Model, tea.Cmd) {
	m.batchPreview = newBatchPreviewWidget(
		msg.Staged, msg.Baseline, msg.Siblings, msg.FocusedMR, msg.KnownIDs, m.styles, m.batchPreviewKeys,
	)
	m.overlay.openOverlay(overlayKindBatchPreview)
	return m, nil
}

func (m Model) handleBatchPreviewConfirmed(msg BatchPreviewConfirmedMsg) (tea.Model, tea.Cmd) {
	m.overlay.closeOverlay()
	if len(msg.Targets) == 0 {
		return m, nil
	}
	cmds := make([]tea.Cmd, len(msg.Targets))
	for i, mr := range msg.Targets {
		mode := mrsvc.ReviewerWriteUnion
		if mr.Key() == msg.FocusedMR.Key() {
			mode = mrsvc.ReviewerWriteEdit
		}
		cmds[i] = makeReviewerWriteCmd(m.baseCtx, m.src, mr, msg.Staged, msg.Baseline, mode, msg.KnownIDs)
	}
	return m, tea.Batch(cmds...)
}

// makeReviewerWriteCmd is the single reviewer-write use case: it wraps
// mrsvc.ApplyReviewerChanges with the snapshot + ID-resolution setup shared by
// both the single-edit save path (reviewerEditorWidget.saveCmd) and each
// per-target write in a batch apply (handleBatchPreviewConfirmed), so that
// setup — previously duplicated and diverging between the two callers — can no
// longer drift out of sync.
//
// mode is mrsvc.ReviewerWriteEdit for the MR the edit was made on and
// mrsvc.ReviewerWriteUnion for any other target, which only ever gains
// reviewers and approvers. baseline is the reviewer list the edit started from.
//
// knownIDs seeds already-resolved usernames, e.g. from the project-members
// fetch the single-edit path ran against its own MR. GitLab user IDs are
// global to the instance, so a seed resolved against one project remains
// valid when writing to another target's project — it lets ApplyReviewerChanges
// skip a redundant GetProjectMembers call for any target sharing a resolved user.
func makeReviewerWriteCmd(
	base context.Context,
	src reviewerWriter,
	target domain.MergeRequest,
	staged, baseline []stagedReviewer,
	mode mrsvc.ReviewerWriteMode,
	knownIDs map[string]int64,
) tea.Cmd {
	projectID := int64(target.ProjectID)
	mrIID := int64(target.IID)

	if mode == mrsvc.ReviewerWriteUnion {
		staged = propagatedPicks(staged)
	}
	// Snapshot everything so the closure captures stable data.
	change := mrsvc.ReviewerChange{
		Staged:   reviewerEdits(staged),
		Baseline: reviewerEdits(baseline),
		Mode:     mode,
	}
	ids := make(map[string]int64, len(knownIDs))
	for k, v := range knownIDs {
		ids[k] = v
	}

	ctx, cancel := context.WithTimeout(base, fetchTimeout)
	return func() tea.Msg {
		defer cancel()
		mr, approversChanged, err := mrsvc.ApplyReviewerChanges(ctx, src, projectID, mrIID, change, ids)
		return ReviewersSavedMsg{MR: mr, ApproversChanged: approversChanged, Err: err}
	}
}

// propagatedPicks returns staged as it applies to an MR other than the one it
// was edited on: a reviewer locked as an approver by a rule mrboard does not
// manage on the edited MR is carried over as a plain reviewer. That rule is not
// the user's pick, so it never turns into a managed-rule entry elsewhere.
func propagatedPicks(staged []stagedReviewer) []stagedReviewer {
	out := make([]stagedReviewer, len(staged))
	for i, s := range staged {
		if s.locked() {
			s.IsApprover = false
			s.LockedBy = nil
		}
		out[i] = s
	}
	return out
}

func reviewerEdits(staged []stagedReviewer) []mrsvc.ReviewerEdit {
	edits := make([]mrsvc.ReviewerEdit, len(staged))
	for i, s := range staged {
		edits[i] = mrsvc.ReviewerEdit{Username: s.Username, IsApprover: s.IsApprover, UserID: s.UserID}
	}
	return edits
}

// makeTicketEnrichCmds returns one fetch command per unique issue key found
// in allMRs. Returns nil when ticketEnricher is nil or no keys are found.
func (m *Model) makeTicketEnrichCmds() tea.Cmd {
	if m.ticketEnricher == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var cmds []tea.Cmd
	for _, mr := range m.allMRs {
		if issueKey := m.keyMatcher.ExtractFromTitle(mr.Title); issueKey != "" {
			if _, ok := seen[issueKey]; !ok {
				seen[issueKey] = struct{}{}
				cmds = append(cmds, makeTicketFetchCmd(m.baseCtx, m.ticketEnricher, issueKey))
			}
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// makeTicketFetchCmd returns a Cmd that calls GetIssueType for issueKey and
// wraps the result in a TicketIssueTypeMsg.
func makeTicketFetchCmd(base context.Context, enricher ticketsvc.TicketEnricher, issueKey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, ticketFetchTimeout)
		defer cancel()
		issueType, err := enricher.GetIssueType(ctx, issueKey)
		return TicketIssueTypeMsg{IssueKey: issueKey, IssueType: issueType, Err: err}
	}
}

// makeSprintFetchCmd returns a Cmd that loads all issue keys for the active sprint
// of the given JIRA board and wraps the result in a SprintIssueKeysMsg.
func makeSprintFetchCmd(base context.Context, enricher ticketsvc.TicketEnricher, boardID int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, ticketFetchTimeout)
		defer cancel()
		sprint, err := enricher.GetActiveSprint(ctx, boardID)
		if err != nil || sprint == nil {
			return SprintIssueKeysMsg{Err: err}
		}
		return SprintIssueKeysMsg{Keys: sprint.IssueKeys, Sprint: sprint}
	}
}

// makeTicketLinkCmds returns one UpsertRemoteLink command per MR that has a
// ticket key in its title. Returns nil when ticketLinker is nil or no MRs have ticket keys.
func (m *Model) makeTicketLinkCmds() tea.Cmd {
	if m.ticketLinker == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, mr := range m.allMRs {
		issueKey := m.keyMatcher.ExtractFromTitle(mr.Title)
		if issueKey == "" || mr.WebURL == "" {
			continue
		}
		cmds = append(cmds, makeTicketLinkCmd(m.baseCtx, m.ticketLinker, mr, issueKey))
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// makeTicketLinkCmd returns a Cmd that calls UpsertRemoteLink for a single MR.
// The globalId format is load-bearing per ADR-0003: changing it orphans existing links.
// The display title is "!{IID} {repoName}: {mrTitle}" — repo name is the last path
// segment of ProjectPath so it stays short and human-readable in the tracker.
func makeTicketLinkCmd(
	base context.Context, linker ticketsvc.TicketLinker, mr domain.MergeRequest, issueKey string,
) tea.Cmd {
	globalID := fmt.Sprintf("mrboard:%d:%d", mr.ProjectID, mr.IID)
	repoName := mr.ProjectPath
	if i := strings.LastIndex(repoName, "/"); i >= 0 {
		repoName = repoName[i+1:]
	}
	displayTitle := fmt.Sprintf("!%d %s: %s", mr.IID, repoName, mr.Title)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, ticketFetchTimeout)
		defer cancel()
		err := linker.UpsertRemoteLink(ctx, issueKey, globalID, displayTitle, mr.WebURL)
		return TicketLinkResultMsg{IssueKey: issueKey, GlobalID: globalID, Err: err}
	}
}

// handleTicketLinkResult surfaces write failures as toast alerts; successes are silent.
func (m Model) handleTicketLinkResult(msg TicketLinkResultMsg) (tea.Model, tea.Cmd) {
	if msg.Err == nil {
		return m, nil
	}
	m.logger.Warn("tui: ticket remote link failed", "issueKey", msg.IssueKey, "globalId", msg.GlobalID, "err", msg.Err)
	return m, m.toast(toast.ErrorAlert, "JIRA link failed: "+msg.IssueKey)
}

// ticketDescLinkKey identifies an MR for description-back-link dedup.
type ticketDescLinkKey struct {
	projectID int
	mrIID     int
}

// makeTicketDescriptionLinkCmds returns one description-back-link command per
// MR that has a ticket key in its title and hasn't already been linked this
// session. Returns nil when ticketBaseURL is unconfigured or no MRs qualify.
// gitlabadpt only ever executes the plain mrsvc.UpdateDescription write it's
// told to make (per ADR-0003); the decision of what to write, whether it's
// already present, and per-session dedup all live here in the TUI.
func (m *Model) makeTicketDescriptionLinkCmds() tea.Cmd {
	if m.ticketBaseURL == "" {
		return nil
	}
	var cmds []tea.Cmd
	for _, mr := range m.allMRs {
		issueKey := m.keyMatcher.ExtractFromTitle(mr.Title)
		if issueKey == "" {
			continue
		}
		key := ticketDescLinkKey{projectID: mr.ProjectID, mrIID: mr.IID}
		if m.ticketDescLinked[key] {
			continue
		}
		m.ticketDescLinked[key] = true // claimed now; removed on error to allow retry next refresh
		cmds = append(cmds, makeTicketDescriptionLinkCmd(m.baseCtx, m.src, m.ticketBaseURL, mr.ProjectID, mr.IID, issueKey))
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// makeTicketDescriptionLinkCmd returns a Cmd that reads the MR description,
// ensures its back-link footer matches issueKey via domain.EnsureJiraLink —
// appending it if absent, replacing it if the MR was retitled onto a
// different ticket, leaving it untouched if already current — and writes any
// change back via the generic mrsvc.MergeRequestSource.UpdateDescription.
func makeTicketDescriptionLinkCmd(
	base context.Context, src mrsvc.MergeRequestSource, ticketBaseURL string, projectID, mrIID int, issueKey string,
) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, ticketFetchTimeout)
		defer cancel()
		desc, _, err := src.GetDetail(ctx, int64(projectID), int64(mrIID))
		if err != nil {
			return TicketDescriptionLinkResultMsg{ProjectID: projectID, MRIID: mrIID, IssueKey: issueKey, Err: err}
		}
		newDesc, changed := domain.EnsureJiraLink(desc, ticketBaseURL, issueKey)
		if !changed {
			return TicketDescriptionLinkResultMsg{ProjectID: projectID, MRIID: mrIID, IssueKey: issueKey}
		}
		err = src.UpdateDescription(ctx, int64(projectID), int64(mrIID), newDesc)
		return TicketDescriptionLinkResultMsg{ProjectID: projectID, MRIID: mrIID, IssueKey: issueKey, Err: err}
	}
}

// handleTicketDescriptionLinkResult surfaces write failures as toast alerts;
// successes are silent. On error the dedup claim is released so the next
// refresh retries. A successful write marks the MR dirty so a landing
// snapshot started before this write completed doesn't undo it — mostly
// moot today since the write only touches GitLab's stored description (not
// a field allMRs carries), but it keeps the guard's write-path coverage
// complete per docs/adr/0005 and forces a fresh phase-2 fetch for the MR.
func (m Model) handleTicketDescriptionLinkResult(msg TicketDescriptionLinkResultMsg) (tea.Model, tea.Cmd) {
	if msg.Err == nil {
		m.dirty.Mark(domain.MRKey{ProjectID: msg.ProjectID, IID: msg.MRIID}, time.Now())
		return m, nil
	}
	delete(m.ticketDescLinked, ticketDescLinkKey{projectID: msg.ProjectID, mrIID: msg.MRIID})
	m.logger.Warn("tui: ticket description link failed", "issueKey", msg.IssueKey, "err", msg.Err)
	return m, m.toast(toast.ErrorAlert, "JIRA back-link failed: "+msg.IssueKey)
}

// makeAutoAssignReviewersCmds returns one reviewer-assignment command per MR
// meeting all four auto-assign criteria (docs/adr/0009). Returns nil when the
// feature is disabled or no MRs qualify.
func (m *Model) makeAutoAssignReviewersCmds() tea.Cmd {
	var cmds []tea.Cmd
	for _, mr := range m.allMRs {
		if cmd := m.tryAutoAssignReviewersCmd(mr); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// tryAutoAssignReviewersCmd returns a Cmd that assigns the team as reviewers
// on mr if it meets every auto-assign criterion (docs/adr/0009) and the
// feature is enabled. Returns nil when disabled or mr doesn't qualify, so
// callers can pass the result straight to tea.Batch. Shared by the post-fetch
// pipeline (makeAutoAssignReviewersCmds) and the undraft flow.
func (m *Model) tryAutoAssignReviewersCmd(mr domain.MergeRequest) tea.Cmd {
	if !m.cfg.AutoAssignReviewers.Enabled {
		return nil
	}
	reviewers, issueKey, ok := domain.AutoAssignCandidates(mr, m.teamRoster, m.keyMatcher)
	if !ok {
		return nil
	}
	return makeAutoAssignReviewersCmd(m.baseCtx, m.src, mr, issueKey, reviewers)
}

// makeAutoAssignReviewersCmd returns a Cmd that writes reviewers to a single
// MR via mrsvc.AutoAssignReviewers.
func makeAutoAssignReviewersCmd(
	base context.Context, src mrsvc.MergeRequestSource, mr domain.MergeRequest, issueKey string, reviewers []domain.User,
) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(base, ticketFetchTimeout)
		defer cancel()
		assigned, err := mrsvc.AutoAssignReviewers(ctx, src, int64(mr.ProjectID), int64(mr.IID), reviewers)
		return AutoAssignResultMsg{
			ProjectID: mr.ProjectID, MRIID: mr.IID, IssueKey: issueKey, Reviewers: reviewers, Assigned: assigned, Err: err,
		}
	}
}

// handleAutoAssignResult logs and toasts every auto-assignment outcome,
// success or failure, since the write notifies the whole team on GitLab and
// should be visible as it happens (docs/adr/0009). A successful write marks
// the MR dirty so a landing snapshot started before this write completed
// doesn't undo it, and forces a fresh phase-2 fetch to pick up the real
// reviewer state (docs/adr/0005).
func (m Model) handleAutoAssignResult(msg AutoAssignResultMsg) (tea.Model, tea.Cmd) {
	mrRef := fmt.Sprintf("!%d", msg.MRIID)
	if msg.Err != nil {
		m.logger.Warn("tui: auto-assign reviewers failed",
			"project_id", msg.ProjectID, "mr_iid", msg.MRIID, "ticket", msg.IssueKey, "err", msg.Err)
		return m, m.toast(toast.ErrorAlert, "Auto-assign failed: "+mrRef)
	}
	if !msg.Assigned {
		m.logger.Info("tui: auto-assign skipped, MR already has reviewers",
			"project_id", msg.ProjectID, "mr_iid", msg.MRIID, "ticket", msg.IssueKey)
		return m, nil
	}
	m.dirty.Mark(domain.MRKey{ProjectID: msg.ProjectID, IID: msg.MRIID}, time.Now())
	m.logger.Info("tui: auto-assigned reviewers",
		"project_id", msg.ProjectID, "mr_iid", msg.MRIID, "ticket", msg.IssueKey,
		"reviewers", domain.Usernames(msg.Reviewers))
	return m, m.toast(toast.InfoAlert, "Auto-assigned team on "+mrRef)
}

// handleMRWriteResultMsg groups background single-MR write-result messages
// under one coreUpdate case, keeping that switch's cyclomatic complexity down.
func (m Model) handleMRWriteResultMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case AutoAssignResultMsg:
		return m.handleAutoAssignResult(msg)
	case undraftRequestedMsg:
		return m, makeUndraftCmd(m.baseCtx, m.src, msg.MR)
	case UndraftResultMsg:
		return m.handleUndraftResult(msg)
	}
	return m, nil
}

// handleUndraftResult toasts the outcome and, on success, updates the MR
// in-place so it moves to its new column immediately (applyMRFilter
// preserves focus by MRKey — see docs/adr/0005 — so the board keeps the
// focused card selected across the move), then chains the same reusable
// auto-assign attempt the post-fetch pipeline runs (docs/adr/0009).
func (m Model) handleUndraftResult(msg UndraftResultMsg) (tea.Model, tea.Cmd) {
	mrRef := fmt.Sprintf("!%d", msg.MR.IID)
	if msg.Err != nil {
		m.logger.Warn("tui: undraft failed", "project_id", msg.MR.ProjectID, "mr_iid", msg.MR.IID, "err", msg.Err)
		return m, m.toast(toast.ErrorAlert, "Undraft failed: "+mrRef)
	}
	updatedMR := msg.MR
	for i, mr := range m.allMRs {
		if mr.ProjectID == updatedMR.ProjectID && mr.IID == updatedMR.IID {
			updatedMR = keepDiffStats(mr, updatedMR)
			m.allMRs[i] = updatedMR
			break
		}
	}
	m.dirty.Mark(updatedMR.Key(), time.Now())
	m.applyMRFilter()
	m.updateTicketKey()
	m.logger.Info("tui: undrafted MR", "project_id", updatedMR.ProjectID, "mr_iid", updatedMR.IID)
	cmds := []tea.Cmd{m.toast(toast.InfoAlert, "Undrafted "+mrRef)}
	if cmd := m.tryAutoAssignReviewersCmd(updatedMR); cmd != nil {
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// handleDiffFetchResult delegates the fetched MRDiff to diffView and updates
// the header stats to match, once the widget confirms the result matches the
// MR it currently has open.
func (m Model) handleDiffFetchResult(msg DiffFetchResultMsg) (tea.Model, tea.Cmd) {
	updated, cmd := m.diffView.Update(msg)
	m.diffView = updated.(diffViewWidget) //nolint:forcetypeassert // diffViewWidget.Update always returns diffViewWidget
	if msg.Err == nil && m.diffView.mr != nil &&
		m.diffView.mr.ProjectID == msg.ProjectID && m.diffView.mr.IID == msg.MRIID {
		added, removed := diffStats(msg.Diff.Files)
		m.header.SetStats(fmt.Sprintf("%d files  +%d -%d", len(msg.Diff.Files), added, removed))
	}
	return m, cmd
}

// applyTheme regenerates all styles from the current theme and dark-mode flag,
// then propagates them to all widgets including open overlays.
func (m *Model) applyTheme() {
	m.styles = NewStyles(m.theme, m.hasDarkBg)
	if m.cfg.LifetimeWarnAfter > 0 {
		m.styles.LifetimeWarn = m.cfg.LifetimeWarnAfter
	}
	if m.cfg.LifetimeErrorAfter > 0 {
		m.styles.LifetimeError = m.cfg.LifetimeErrorAfter
	}
	m.header.SetStyles(m.styles)
	m.board.SetStyles(m.styles)
	m.footer.SetStyles(m.styles)
	m.helpModal.SetStyles(m.styles)
	m.detail.SetStyles(m.styles)
	m.diffView.SetStyles(m.styles)
	m.loadView.SetStyles(m.styles)
	m.settings.styles = m.styles
	if m.reviewerEditor != nil {
		m.reviewerEditor.styles = m.styles
	}
	if m.batchPreview != nil {
		m.batchPreview.styles = m.styles
	}
	m.versionw.SetStyles(m.styles)
	if m.confirm != nil {
		m.confirm.styles = m.styles
	}
	if m.quitConfirm != nil {
		m.quitConfirm.styles = m.styles
	}
	if m.actionsMenu != nil {
		m.actionsMenu.styles = m.styles
	}
}

func (m *Model) applyMRFilter() {
	m.buildTicketIndex()
	m.userMap = mrsvc.BuildUserMap(m.allMRs)
	src := m.inFetchScope(m.allMRs)
	mrs := mrsvc.FilterAndSort(src, m.filterOptions())
	displayMRs := visibleMRs(mrs, m.currentUser)
	m.board.SetLayout(m.boardLayout())
	m.board.SetAttention(attentionKeys(displayMRs, m.currentUser))
	m.selected = m.board.SetMRs(displayMRs, m.selected)
	m.header.SetMRs(displayMRs)
	m.header.SetFilterState(len(src), m.headerFilterState())
	m.setHeaderSprint()
	m.refreshLoad()
}

// boardLayout is the lane layout from the current user's point of view while
// My View is on, and the phase layout otherwise.
func (m *Model) boardLayout() boardLayout {
	if m.viewMode == domain.ViewMine && m.currentUser != "" {
		return laneLayout(m.currentUser)
	}
	return phaseLayout()
}

// setHeaderSprint hands the header the held sprint, or clears it.
func (m *Model) setHeaderSprint() {
	if m.sprint == nil {
		m.header.SetSprint("", time.Time{})
		return
	}
	m.header.SetSprint(m.sprint.Name, m.sprint.End)
}

// filterOptions are the header filters and board sort as the board applies them.
func (m *Model) filterOptions() mrsvc.FilterOptions {
	return mrsvc.FilterOptions{
		MyView:             m.viewMode == domain.ViewMine,
		CurrentUser:        m.currentUser,
		OnlyTicketKey:      m.filteredTicket,
		OnlyAuthor:         m.filteredAuthor,
		SortField:          m.sortField.stateKey(),
		SortDesc:           m.sortDesc,
		Phases:             m.filter.Phases,
		Lanes:              m.filter.Lanes,
		ExcludedAssignees:  m.filter.ExcludedAssignees,
		ExcludedReviewers:  m.filter.ExcludedReviewers,
		ExcludedTicketKeys: m.filter.ExcludedTicketKeys,
		ExcludeTicketless:  m.filter.ExcludeTicketless,
		SprintFilter:       m.sprintFilterActive,
		SprintKeys:         m.sprintIssueKeys,
		KeyMatcher:         m.keyMatcher,
	}
}

// headerFilterState summarizes the active filters for the header bar. Counts
// are of values hidden, not of values kept: the bar reports what the board is
// withholding. The denominator paired with it is the population the filters ran
// against — src, not allMRs — so that every segment on the bar accounts for
// part of the gap, and the reviewer-MR fetch scope (which grows the population
// rather than trimming it) stays out of the arithmetic.
func (m *Model) headerFilterState() headerFilterState {
	s := headerFilterState{
		Mine:      m.viewMode == domain.ViewMine,
		Viewer:    m.currentUser,
		Sprint:    m.sprintFilterActive,
		Ticket:    m.filteredTicket,
		Author:    m.filteredAuthor,
		Assignees: len(m.filter.ExcludedAssignees),
		Reviewers: len(m.filter.ExcludedReviewers),
		Tickets:   len(m.filter.ExcludedTicketKeys),
	}
	// A nil map means every column is shown; a non-nil one always carries every
	// column of its layout, so the hidden count is however many are set false.
	// Each layout counts its own map: phases for the team view, lanes for the
	// point of view.
	if m.boardLayout().viewer == "" {
		for _, shown := range m.filter.Phases {
			if !shown {
				s.Columns++
			}
		}
	} else {
		for _, shown := range m.filter.Lanes {
			if !shown {
				s.Columns++
			}
		}
	}
	if m.filter.ExcludeTicketless {
		s.Tickets++
	}
	return s
}

// inFetchScope drops reviewer-sourced MRs while the reviewer-MRs setting is
// off: they stay cached from when it was on, but are not in scope.
func (m *Model) inFetchScope(mrs []domain.MergeRequest) []domain.MergeRequest {
	if m.includeReviewerMRs {
		return mrs
	}
	out := make([]domain.MergeRequest, 0, len(mrs))
	for _, mr := range mrs {
		if !mr.ReviewerSource {
			out = append(out, mr)
		}
	}
	return out
}

func visibleMRs(mrs []domain.MergeRequest, _ string) []domain.MergeRequest {
	return mrs
}

// attentionKeys returns the keys of the MRs whose ball is in username's court.
// It is nil when username is empty or nothing needs them.
func attentionKeys(mrs []domain.MergeRequest, username string) map[domain.MRKey]bool {
	var keys map[domain.MRKey]bool
	for _, mr := range mrs {
		if !mr.NeedsAttention(username) {
			continue
		}
		if keys == nil {
			keys = make(map[domain.MRKey]bool)
		}
		keys[mr.Key()] = true
	}
	return keys
}

// buildTicketIndex rebuilds ticketIndex from allMRs. MRs without a detectable ticket
// key are omitted; empty key "" is never stored.
func (m *Model) buildTicketIndex() {
	idx := make(map[string][]domain.MergeRequest, len(m.allMRs))
	for _, mr := range m.allMRs {
		if key := m.keyMatcher.ExtractFromTitle(mr.Title); key != "" {
			idx[key] = append(idx[key], mr)
		}
	}
	m.ticketIndex = idx
}

// SiblingMRs returns all MRs in allMRs that share the given ticket issue key.
// Returns nil when issueKey is empty or no MRs match.
func (m Model) SiblingMRs(issueKey string) []domain.MergeRequest {
	if issueKey == "" {
		return nil
	}
	return m.ticketIndex[issueKey]
}

func (m *Model) saveState() {
	load := m.loadView.Settings()
	if err := m.store.Save(domain.AppState{
		LoadGroup:          load.groupKey(),
		LoadSort:           load.sortKey(),
		LoadRemaining:      load.remaining,
		SortField:          m.sortField.stateKey(),
		SortDesc:           m.sortDesc,
		ViewMode:           m.viewMode,
		ThemeName:          m.themeName,
		ThemeMode:          m.themeMode,
		Filter:             m.filter,
		IncludeReviewerMRs: m.includeReviewerMRs,
		ExcludeAssignedMRs: !m.includeAssignedMRs,
		SprintFilter:       m.sprintFilterActive,
		LastSeenVersion:    m.lastSeen,
	}); err != nil {
		m.logger.Error("statestore: save failed", "err", err)
	}
}

// applyNewsPlan adopts what the launch decided about the changelog. A seen
// version to record is written on top of the state as it was loaded, so the
// session's own overrides (a --theme flag) are not persisted by the way.
func (m *Model) applyNewsPlan(plan newsPlan, loaded domain.AppState) {
	m.news = plan.feed
	m.lastSeen = loaded.LastSeenVersion
	m.helpModal.SetNews(plan.feed)
	m.versionw.setNews(plan.feed.hasUnseen())
	if !plan.record {
		return
	}
	m.lastSeen = plan.seen
	loaded.LastSeenVersion = plan.seen
	if err := m.store.Save(loaded); err != nil {
		m.logger.Error("statestore: save failed", "err", err)
	}
}

// markNewsSeen records that the user has read the changelog up to the running
// release: the badge and the key markers clear, and ? opens on the keys again.
func (m *Model) markNewsSeen() {
	if !m.news.hasUnseen() {
		return
	}
	m.news = m.news.markSeen()
	m.lastSeen = m.news.running
	m.helpModal.SetNews(m.news)
	m.versionw.setNews(false)
	m.saveState()
}

// saveSnapshot persists the current board data and stamps the age shown in the
// header (docs/adr/0005, "Non-blocking refresh"). Called on every successful
// fetch swap, not just at boot.
func (m *Model) saveSnapshot() {
	m.snapshotWrittenAt = time.Now()
	if err := m.snapshotStore.Save(m.allMRs); err != nil {
		m.logger.Error("snapshotstore: save failed", "err", err)
	}
}

func hasReviewerSourceMR(mrs []domain.MergeRequest) bool {
	for _, mr := range mrs {
		if mr.ReviewerSource {
			return true
		}
	}
	return false
}

// copyURLCmd puts url on the clipboard. The native clipboard (pbcopy, xclip,
// wl-copy, Windows API) is written first because many terminals ignore OSC 52;
// OSC 52 is always sent as well so the copy still reaches the local clipboard
// over SSH, where the native one would be the remote host's.
func copyURLCmd(url string) tea.Cmd {
	native := func() tea.Msg {
		if err := desktop.WriteClipboard(url); err != nil {
			slog.Warn("native clipboard write failed", "err", err)
		}
		return nil
	}
	return tea.Batch(native, tea.SetClipboard(url), toastCmd(toast.InfoAlert, "MR URL copied ✓"))
}

func openBrowser(url string) tea.Cmd {
	return func() tea.Msg {
		if err := desktop.OpenURL(url); err != nil {
			slog.Warn("open in browser failed", "url", url, "err", err)
		}
		return nil
	}
}
