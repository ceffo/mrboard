package core

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/ceffo/mrboard/internal/adapters/demoadpt"
	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	ilog "github.com/ceffo/mrboard/internal/log"
)

// applyDemoSettings overlays a fixture's settings onto the demo config. An unset
// setting leaves the config.DemoConfig default in place.
func applyDemoSettings(cfg *config.AppConfig, s demoadpt.Settings) {
	if s.CurrentUser != "" {
		cfg.CurrentUser = s.CurrentUser
	}
	if len(s.Team) > 0 {
		cfg.Sources = []config.Source{{Type: "user", IDs: s.Team}}
	}
	cfg.AutoAssignReviewers.Enabled = s.AutoAssignReviewers
	cfg.Notifications.Teams.AnnounceApproverChanges = s.AnnounceApproverChanges
}

// demoNoJiraEnv names the environment switch that clears the demo's Jira board,
// so the settings-missing paths (sprint filter, dimmed help rows) can be
// exercised against the demo dataset.
const demoNoJiraEnv = "MRBOARD_DEMO_NO_JIRA"

// applyDemoEnv overlays the demo's environment switches onto the config. Each
// switch clears one setting and nothing else; a value strconv.ParseBool reads as
// false, or does not parse, leaves the setting in place.
func applyDemoEnv(cfg *config.AppConfig) {
	on, err := strconv.ParseBool(os.Getenv(demoNoJiraEnv))
	if err == nil && on {
		cfg.Jira.BoardID = 0
	}
}

// NewDemo wires the application against the built-in demo dataset: no clients,
// no credentials, no network.
//
// It is a separate constructor rather than a branch inside New because New
// builds the real state and snapshot stores, and both create their directories
// under the user's XDG paths at construction time. Demo mode must not touch
// those, so the only safe thing is never to call them.
//
// fixture names the embedded dataset ("" for the default); the dataset's own
// settings are applied onto cfg, which is the demo's in-memory config.
func NewDemo(_ context.Context, cfg *config.AppConfig, fixture string) (*Core, error) {
	logCfg := cfg.LogConfig()
	logger, closer, err := ilog.New(ilog.Config{Path: logCfg.Path, Level: logCfg.Level})
	if err != nil {
		return nil, err
	}

	adpt, err := demoadpt.New(demoadpt.Config{
		Now:     time.Now(),
		Fixture: fixture,
		BaseURL: cfg.GitLab.URL,
		Logger:  logger,
	})
	if err != nil {
		closer.Close()
		return nil, err
	}
	applyDemoSettings(cfg, adpt.Settings())
	applyDemoEnv(cfg)

	// One instance serves both ticket ports, as in New.
	ticketAdpt := adpt.Tickets()
	var approverClaims mrsvc.ApproverClaims
	if cfg.Notifications.Teams.AnnounceApproverChanges {
		approverClaims = adpt.ApproverClaims()
	}
	return &Core{
		ApproverClaims:      approverClaims,
		MRSource:            adpt.MRSource(),
		StateStore:          adpt.StateStore(),
		SnapshotStore:       adpt.SnapshotStore(),
		MergedSnapshotStore: adpt.MergedSnapshotStore(),
		Notifier:            adpt.Notifier(),
		TicketEnricher:      ticketAdpt,
		TicketLinker:        ticketAdpt,
		UpdateChecker:       adpt.UpdateChecker(),
		Config:              cfg,
		Logger:              logger,
		logCloser:           closer,
	}, nil
}
