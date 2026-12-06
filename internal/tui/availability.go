package tui

import (
	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/ticketsvc"
)

// Reasons an action is turned off. Config reasons name the missing setting;
// right-now reasons describe the state that rules the action out.
const (
	reasonNoCurrentUser   = "needs current_user in the config"
	reasonNoSprintBoard   = "needs jira.board_id in the config"
	reasonNoTrackerAccess = "needs jira.instance_url, jira.email and jira.api_token in the config"
	reasonNoTicketURL     = "needs jira.instance_url in the config"
	reasonNoNotifier      = "needs notifications.teams.webhook_url in the config"
	reasonUpdateCheckOff  = "needs update_check.enabled in the config"
	reasonNoUpdate        = "no newer release found"
	reasonNoMRSelected    = "no MR is selected"
	reasonMRHasNoTicket   = "this MR has no Jira ID"
)

// setAvailability turns a on, or off with the given kind and reason.
func setAvailability(a *Action, available bool, kind UnavailableKind, reason string) {
	if available {
		a.Enable()
		return
	}
	a.Disable(kind, reason)
}

// applyConfigAvailability sets every action whose availability follows the
// configuration alone, both ways, so the shared keymaps are deterministic
// across Model constructions. The ticket-open action also depends on the
// selected MR and is settled by Model.updateTicketKey.
func applyConfigAvailability(
	keys *BoardKeyMap, loadKeys *LoadKeyMap, cfg *config.Config,
	notifier domain.Notifier, enricher ticketsvc.TicketEnricher,
) {
	hasUser := cfg.CurrentUser != ""
	setAvailability(&keys.ToggleView, hasUser, UnavailableByConfig, reasonNoCurrentUser)
	setAvailability(&loadKeys.ToggleView, hasUser, UnavailableByConfig, reasonNoCurrentUser)
	setAvailability(&keys.Notify, notifier != nil, UnavailableByConfig, reasonNoNotifier)
	setAvailability(&keys.Sprint, cfg.Jira.BoardID != 0, UnavailableByConfig, reasonNoSprintBoard)
	switch {
	case cfg.Jira.BoardID == 0:
		keys.Load.Disable(UnavailableByConfig, reasonNoSprintBoard)
	case enricher == nil:
		keys.Load.Disable(UnavailableByConfig, reasonNoTrackerAccess)
	default:
		keys.Load.Enable()
	}
}

// settleTicketKey turns the open-ticket action on or off for the focused MR,
// with the reason it is off: no tracker URL configured (config), no MR
// focused, or the MR title carrying no ticket ID (state).
func settleTicketKey(a *Action, baseURL string, mr *domain.MergeRequest, ticketID string) {
	switch {
	case baseURL == "":
		a.Disable(UnavailableByConfig, reasonNoTicketURL)
	case mr == nil:
		a.Disable(UnavailableRightNow, reasonNoMRSelected)
	case ticketID == "":
		a.Disable(UnavailableRightNow, reasonMRHasNoTicket)
	default:
		a.Enable()
	}
}

// unavailableText is the toast raised when the key of a turned-off action is
// pressed: the action's label and the reason it is off.
func unavailableText(a *Action, why Unavailable) string {
	return a.Help().Desc + ": " + why.Reason
}
