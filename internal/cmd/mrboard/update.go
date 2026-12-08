package mrboardcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"charm.land/huh/v2"

	"github.com/ceffo/mrboard/internal/domain/changelog"
	"github.com/ceffo/mrboard/internal/domain/service/updatesvc"
	"github.com/ceffo/mrboard/internal/selfupdate"
)

// updateNotesMaxLines is the most lines of release notes the launch prompt
// shows above its question, so a long upgrade path never pushes the question
// off a short terminal.
const updateNotesMaxLines = 12

// runSelfUpdate backs `mrboard --update`: check for a newer release and, if
// there is one, run the upgrade. The check is forced past the cache — the
// user asked for the current answer, not a remembered one.
func runSelfUpdate(ctx context.Context, checker updatesvc.UpdateChecker, version string, out io.Writer) error {
	if checker == nil {
		return errors.New("update checks are disabled (set update_check.enabled: true)")
	}

	info, err := checker.CheckForUpdate(ctx, version, updatesvc.CheckOptions{Force: true})
	if err != nil {
		return fmt.Errorf("check for update: %w", err)
	}

	switch {
	case info.Available:
		fmt.Fprintf(out, "updating mrboard %s → %s\n", version, info.Latest)
		return runUpgrade(out)
	case info.Latest == "":
		fmt.Fprintf(out, "mrboard %s: no published release to compare against\n", version)
	default:
		fmt.Fprintf(out, "mrboard %s is the latest release\n", version)
	}
	return nil
}

// runUpgrade streams the upgrade's output straight to the terminal: brew
// takes minutes and reports its own progress, which is more useful than
// mrboard buffering it and replaying it at the end. The run is not bound to
// the command context — interrupting brew partway through leaves Homebrew in
// a worse state than letting it finish (docs/adr/0010-self-update-check.md).
func runUpgrade(out io.Writer) error {
	cmd := selfupdate.ExecCmd()
	cmd.Stdout, cmd.Stderr, cmd.Stdin = out, os.Stderr, os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run %q: %w", selfupdate.Command, err)
	}
	fmt.Fprintln(out, selfupdate.SuccessMessage)
	return nil
}

// checkAndOfferUpdate runs the launch-time update check (root.go's RunE,
// docs/adr/0010-self-update-check.md): before the TUI starts, check for a
// newer release and, when interactive is true, offer to install it via
// confirm. It returns the check result so the caller can seed the TUI's own
// badge without forcing a second live check moments later, and whether it
// already ran the upgrade — the caller must not launch the TUI in that case,
// since the process in memory would still be the old binary. interactive is
// decided by the caller (an isatty check on the real stdin), and confirm is
// injected (production passes confirmUpdate, its huh dialog), so this
// function stays testable without a real terminal.
//
// A disabled checker or a non-release build (selfupdate.DevVersion) skips the
// network call entirely, matching the version widget's own gating. A check
// failure is logged and swallowed rather than blocking launch: the check is a
// background nicety, not something the user asked for directly the way
// `mrboard --update` is.
func checkAndOfferUpdate(
	ctx context.Context, checker updatesvc.UpdateChecker, version string, interactive bool,
	confirm func(version string, info updatesvc.Info) bool, out io.Writer, logger *slog.Logger,
) (updatesvc.Info, bool) {
	if checker == nil || version == selfupdate.DevVersion {
		return updatesvc.Info{}, false
	}

	info, err := checker.CheckForUpdate(ctx, version, updatesvc.CheckOptions{Force: true})
	if err != nil {
		logger.Debug("update check failed", "err", err)
		return updatesvc.Info{}, false
	}
	if !info.Available || !interactive {
		return info, false
	}

	if !confirm(version, info) {
		return info, false
	}

	if err := runUpgrade(out); err != nil {
		fmt.Fprintf(out, "update failed: %s\n", err)
		return info, false
	}
	return info, true
}

// confirmUpdate shows huh's interactive Yes/No dialog offering to install the
// available update. Cancelling (Esc/Ctrl-C, huh.ErrUserAborted) counts as
// declining, same as answering no.
func confirmUpdate(version string, info updatesvc.Info) bool {
	var yes bool
	if err := updateConfirmField(version, info).Value(&yes).Run(); err != nil {
		return false
	}
	return yes
}

// updateConfirmField builds the confirm prompt offering to install an
// update. Split out from confirmUpdate so its wording and default can be
// verified deterministically (Confirm.RunAccessible) without a real terminal.
func updateConfirmField(version string, info updatesvc.Info) *huh.Confirm {
	return huh.NewConfirm().
		Title(fmt.Sprintf("mrboard %s → %s is available", version, info.Latest)).
		Description(updatePromptDescription(info)).
		Affirmative("Update").
		Negative("Not now")
}

// updatePromptDescription is the text under the prompt's title: what the newer
// releases bring, when they are known, then the question.
func updatePromptDescription(info updatesvc.Info) string {
	question := fmt.Sprintf("Run `%s`?", selfupdate.Command)
	if len(info.Releases) == 0 {
		return question
	}
	return changelog.RenderPlain(info.Releases, updateNotesMaxLines) + "\n\n" + question
}
