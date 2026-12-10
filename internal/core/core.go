// Package core is the composition root for mrboard binaries.
// It wires concrete adapter types to service interfaces.
// No TUI imports are allowed here.
package core

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"

	"github.com/spf13/afero"

	"github.com/ceffo/mrboard/internal/adapters/githubadpt"
	"github.com/ceffo/mrboard/internal/adapters/gitlabadpt"
	"github.com/ceffo/mrboard/internal/adapters/jiraadpt"
	"github.com/ceffo/mrboard/internal/adapters/snapshotstore"
	"github.com/ceffo/mrboard/internal/adapters/statestore"
	"github.com/ceffo/mrboard/internal/adapters/teamsnotify"
	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	"github.com/ceffo/mrboard/internal/domain/service/ticketsvc"
	"github.com/ceffo/mrboard/internal/domain/service/updatesvc"
	ilog "github.com/ceffo/mrboard/internal/log"
	"github.com/ceffo/mrboard/pkg/diskstore"
	pkggithub "github.com/ceffo/mrboard/pkg/github"
	pkggitlab "github.com/ceffo/mrboard/pkg/gitlab"
	pkgjira "github.com/ceffo/mrboard/pkg/jira"
)

// updateCheckRepoOwner/updateCheckRepo identify the GitHub repository mrboard
// checks for its own newer releases. Fixed, not user-configurable — the
// update check is about this binary's own upstream, not a general-purpose
// GitHub integration.
const (
	updateCheckRepoOwner = "ceffo"
	updateCheckRepo      = "mrboard"
)

// Core holds every dependency a binary needs, fully wired.
type Core struct {
	MRSource      mrsvc.MergeRequestSource
	StateStore    domain.StateStore
	SnapshotStore domain.SnapshotStore
	// MergedSnapshotStore holds the merged MRs listed since the active sprint's
	// start, apart from the board snapshot (docs/adr/0015).
	MergedSnapshotStore domain.MergedSnapshotStore
	Notifier            domain.Notifier
	// ApproverClaims is non-nil only when approver announcements are enabled and a notifier is wired.
	ApproverClaims mrsvc.ApproverClaims
	TicketEnricher ticketsvc.TicketEnricher // nil when the issue tracker is not configured
	TicketLinker   ticketsvc.TicketLinker   // nil when not configured; same adapter instance as TicketEnricher
	UpdateChecker  updatesvc.UpdateChecker  // nil when update_check.enabled is false
	Config         *config.AppConfig
	Logger         *slog.Logger
	logCloser      io.Closer
}

// New builds all services from the provided config.
func New(_ context.Context, cfg *config.AppConfig) (*Core, error) {
	// 1. Logger
	logCfg := cfg.LogConfig()
	logger, closer, err := ilog.New(ilog.Config{Path: logCfg.Path, Level: logCfg.Level})
	if err != nil {
		return nil, err
	}

	// 2. GitLab client
	clientCfg := cfg.GitLabClientConfig()
	client, err := pkggitlab.NewClient(pkggitlab.Config{
		URL:     clientCfg.URL,
		Token:   clientCfg.Token,
		Timeout: clientCfg.Timeout,
	}, logger)
	if err != nil {
		closer.Close()
		return nil, err
	}

	// 3. GitLab adapter
	adptCfg := cfg.GitLabAdapterConfig()
	sources := make([]mrsvc.Source, len(adptCfg.Sources))
	for i, s := range adptCfg.Sources {
		sources[i] = mrsvc.Source{
			Type: mrsvc.SourceType(s.Type),
			IDs:  s.IDs,
		}
	}
	attrsCache, err := gitlabadpt.NewGitAttributesCache(diskstore.Config{
		FS:  afero.NewOsFs(),
		Dir: filepath.Join(config.XDGCacheDir(), "gitattributes"),
	})
	if err != nil {
		closer.Close()
		return nil, err
	}
	adapter := gitlabadpt.New(client, gitlabadpt.Config{
		Sources:           sources,
		ExcludedAuthors:   adptCfg.ExcludedAuthors,
		ReviewerUsernames: deriveReviewerUsernames(sources, adptCfg.CurrentUser),
		AssigneeUsername:  adptCfg.CurrentUser,
		ClaimSettle:       gitlabadpt.DefaultClaimSettle,
		GitAttributes:     attrsCache,
	})

	// 4. State store
	store, err := statestore.New(statestore.Config{Dir: config.XDGDataDir()})
	if err != nil {
		closer.Close()
		return nil, err
	}

	// 4b. Snapshot store (incremental-fetch cache, see docs/adr/0005)
	snapStore, err := snapshotstore.New(snapshotstore.Config{Dir: config.XDGCacheDir()})
	if err != nil {
		closer.Close()
		return nil, err
	}
	mergedStore, err := snapshotstore.NewMerged(snapshotstore.Config{Dir: config.XDGCacheDir()})
	if err != nil {
		closer.Close()
		return nil, err
	}

	// keyMatcher is the single source of truth for ticket-key extraction and
	// case normalization, shared by every consumer that parses or matches a
	// ticket key (jiraadpt here, and internal/tui independently builds its
	// own equal-by-construction matcher from the same cfg.Jira setting).
	keyMatcher := domain.NewTicketKeyMatcher(cfg.Jira.CaseInsensitiveTicketMatch)

	var notifier domain.Notifier
	if teamsCfg := cfg.Notifications.Teams; teamsCfg.WebhookURL != "" {
		notifier = teamsnotify.New(teamsnotify.Config{
			WebhookURL:    teamsCfg.WebhookURL,
			UserMappings:  teamsCfg.UserMappings,
			UserIDs:       teamsCfg.UserIDs,
			TicketBaseURL: cfg.Jira.InstanceURL,
			KeyMatcher:    keyMatcher,
		}, logger)
	}

	// 5. Issue-tracker adapter (optional — only wired when all three credentials
	// are present). The same *jiraadpt.JiraAdapter instance satisfies both
	// TicketEnricher and TicketLinker so the session sync.Map for remote-link
	// dedup is shared.
	var ticketEnricher ticketsvc.TicketEnricher
	var ticketLinker ticketsvc.TicketLinker
	if j := cfg.Jira; j.InstanceURL != "" && j.Email != "" && j.APIToken != "" {
		jiraClient := pkgjira.NewClient(pkgjira.Config{
			InstanceURL: j.InstanceURL,
			Email:       j.Email,
			APIToken:    j.APIToken,
		})
		adpt, err := jiraadpt.New(jiraClient, jiraadpt.Config{
			FS:             afero.NewOsFs(),
			CacheDir:       filepath.Join(config.XDGCacheDir(), "jira"),
			TTL:            j.CacheTTL,
			SprintCacheTTL: j.SprintCacheTTL,
			LinkIconURL:    j.RemoteLinkIconURL,
			KeyMatcher:     keyMatcher,
		}, logger)
		if err != nil {
			closer.Close()
			return nil, err
		}
		ticketEnricher = adpt
		ticketLinker = adpt
	}

	// 6. Update-check adapter (docs/adr/0010) — optional, gated on config.
	var updateChecker updatesvc.UpdateChecker
	if cfg.UpdateCheck.Enabled {
		ghClient := pkggithub.NewClient(pkggithub.Config{Owner: updateCheckRepoOwner, Repo: updateCheckRepo})
		ghAdpt, err := githubadpt.New(ghClient, githubadpt.Config{
			FS:       afero.NewOsFs(),
			CacheDir: filepath.Join(config.XDGCacheDir(), "release"),
			TTL:      cfg.UpdateCheck.CacheTTL,
		}, logger)
		if err != nil {
			closer.Close()
			return nil, err
		}
		updateChecker = ghAdpt
	}

	var approverClaims mrsvc.ApproverClaims
	if notifier != nil && cfg.Notifications.Teams.AnnounceApproverChanges {
		approverClaims = adapter
	}

	return &Core{
		MRSource:            adapter,
		ApproverClaims:      approverClaims,
		StateStore:          store,
		SnapshotStore:       snapStore,
		MergedSnapshotStore: mergedStore,
		Notifier:            notifier,
		TicketEnricher:      ticketEnricher,
		TicketLinker:        ticketLinker,
		UpdateChecker:       updateChecker,
		Config:              cfg,
		Logger:              logger,
		logCloser:           closer,
	}, nil
}

// Close releases resources held by Core (e.g. the log file).
func (c *Core) Close(_ context.Context) error {
	if c.logCloser != nil {
		return c.logCloser.Close()
	}
	return nil
}

// deriveReviewerUsernames collects usernames from user-type sources and appends
// currentUser, deduplicating across both sets.
func deriveReviewerUsernames(sources []mrsvc.Source, currentUser string) []string {
	seen := map[string]struct{}{}
	var names []string
	for _, src := range sources {
		if src.Type == mrsvc.SourceTypeUser {
			for _, id := range src.IDs {
				if _, ok := seen[id]; !ok {
					seen[id] = struct{}{}
					names = append(names, id)
				}
			}
		}
	}
	if currentUser != "" {
		if _, ok := seen[currentUser]; !ok {
			names = append(names, currentUser)
		}
	}
	return names
}
