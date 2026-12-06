// Package mrboardcmd wires the cobra CLI and boots the application.
package mrboardcmd

import (
	"context"
	"errors"
	"os"

	"charm.land/fang/v2"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/ceffo/mrboard/internal/adapters/changelogbundle"
	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/core"
	ilog "github.com/ceffo/mrboard/internal/log"
	"github.com/ceffo/mrboard/internal/tui"
)

// Version is set at build time via -ldflags.
var Version = "dev"

type coreKey struct{}

// Execute is the entry point called by cmd/mrboard/main.go. fang supplies the
// styled help, version and error output, and adds `man` and completions.
func Execute(ctx context.Context) error {
	return fang.Execute(ctx, buildRootCmd(), fang.WithVersion(Version))
}

func buildRootCmd() *cobra.Command {
	var cfgPath string
	var logLevel string
	var logFile string
	var themeOverride string
	var modeOverride string
	var demoMode bool
	var demoFixture string
	var updateOnly bool
	var c *core.Core

	// bootCore loads config and wires up the application. Only commands that
	// actually need a live GitLab/JIRA client call this from their own PreRunE —
	// it must not run as a PersistentPreRunE, since that would also apply it to
	// commands like `version` and cobra's built-in `completion` that must work
	// without any config present (e.g. Homebrew's completion-generation step
	// runs the binary in a sandbox with no config file at all).
	bootCore := func(cmd *cobra.Command) error {
		// Demo mode builds its config in memory and wires the built-in dataset,
		// so it works with no config file and no network at all.
		var cfg *config.AppConfig
		var err error
		if demoFixture != "" && !demoMode {
			return errors.New("--demo-fixture only applies together with --demo")
		}
		if demoMode {
			if cfgPath != "" {
				return errors.New("--demo uses the built-in dataset and cannot be combined with --config")
			}
			cfg = config.DemoConfig()
		} else if cfg, err = config.Load(cfgPath); err != nil {
			return err
		}
		if logLevel != "" {
			cfg.Log.Level = logLevel
		}
		if logFile != "" {
			cfg.Log.Path = logFile
		}
		boot := core.New
		if demoMode {
			boot = func(ctx context.Context, cfg *config.AppConfig) (*core.Core, error) {
				return core.NewDemo(ctx, cfg, demoFixture)
			}
		}
		built, err := boot(cmd.Context(), cfg)
		if err != nil {
			return err
		}
		c = built
		ctx := ilog.WithLogger(cmd.Context(), c.Logger)
		ctx = context.WithValue(ctx, coreKey{}, c)
		cmd.SetContext(ctx)
		c.Logger.Info("mrboard startup", "version", Version, "log_level", cfg.Log.Level, "current_user", cfg.CurrentUser)
		return nil
	}

	root := &cobra.Command{
		Use:          "mrboard",
		Short:        "GitLab MR review board for daily standups",
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			return bootCore(cmd)
		},
		PersistentPostRunE: func(_ *cobra.Command, _ []string) error {
			if c != nil {
				c.Logger.Info("mrboard shutdown")
				return c.Close(context.Background())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if updateOnly {
				return runSelfUpdate(cmd.Context(), c.UpdateChecker, Version, cmd.OutOrStdout())
			}
			info, updated := checkAndOfferUpdate(
				cmd.Context(), c.UpdateChecker, Version, isatty.IsTerminal(os.Stdin.Fd()),
				confirmUpdate, cmd.OutOrStdout(), c.Logger)
			if updated {
				return nil
			}
			releases, err := changelogbundle.Load()
			if err != nil {
				// The changelog is a nicety: a build that cannot read its own still runs.
				c.Logger.Warn("changelog bundle unreadable; What's new will be empty", "err", err)
			}
			opts := tui.Options{
				ThemeOverride:    themeOverride,
				ModeOverride:     modeOverride,
				PrecheckedUpdate: &info,
				Changelog:        releases,
			}
			return execBoard(cmd.Context(), c, Version, opts, cmd.OutOrStdout())
		},
	}

	root.PersistentFlags().StringVarP(&cfgPath, "config", "c", "", "config file path (default: XDG search)")
	root.PersistentFlags().StringVar(&logLevel, "log-level", "", "log level override (debug|info|warn|error)")
	root.PersistentFlags().StringVar(&logFile, "log-file", "", "log file path override (default: config's log.path)")
	root.PersistentFlags().BoolVar(&demoMode, "demo", false,
		"run against the built-in demo dataset — no config file, no token, no network")
	root.PersistentFlags().StringVar(&demoFixture, "demo-fixture", "",
		"with --demo, the named dataset to run against instead of the default (for development)")
	if err := root.PersistentFlags().MarkHidden("demo-fixture"); err != nil {
		panic(err) // the flag was registered on the line above
	}
	root.Flags().BoolVar(&updateOnly, "update", false,
		"check for a newer mrboard release, install it if there is one, and exit")
	root.Flags().StringVar(&themeOverride, "theme", "", "session theme (default, dracula, nord, tokyo-night, monokai)")
	root.Flags().StringVar(&modeOverride, "mode", "", "colour mode for this session (auto, dark, light)")

	fetchCmd := buildFetchCmd()
	fetchCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		return bootCore(cmd)
	}
	root.AddCommand(fetchCmd)

	loadCmd := buildLoadCmd()
	loadCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		return bootCore(cmd)
	}
	root.AddCommand(loadCmd)

	autoCmd := buildAutoCmd()
	autoCmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		return bootCore(cmd)
	}
	root.AddCommand(autoCmd)

	root.AddCommand(buildVersionCmd())

	return root
}
