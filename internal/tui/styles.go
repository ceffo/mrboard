package tui

import (
	"image/color"
	"time"

	lip "charm.land/lipgloss/v2"

	"github.com/ceffo/mrboard/pkg/theme"
)

// Styles holds all lipgloss styles used by mrboard widgets.
type Styles struct {
	Card                        lip.Style
	CardAuthor                  lip.Style
	CardFocused                 lip.Style
	CardFocusedInactive         lip.Style
	CardAttention               lip.Style // unfocused card whose ball is in the current user's court
	CardMeta                    lip.Style
	CardTitle                   lip.Style
	ColumnBorder                lip.Style
	ColumnBorderFocused         lip.Style
	ColumnBorderFocusedInactive lip.Style
	ColumnHeader                lip.Style
	DetailBody                  lip.Style
	DetailMeta                  lip.Style
	DetailPanel                 lip.Style
	DetailSectionHeader         lip.Style
	DetailTitle                 lip.Style
	DurationOk                  lip.Style
	DurationUrgent              lip.Style
	DurationWarning             lip.Style
	EmptyColumn                 lip.Style
	ErrorMsg                    lip.Style
	Footer                      lip.Style
	FooterKey                   lip.Style
	FooterSep                   lip.Style
	FooterVersion               lip.Style
	FooterUpdateBadge           lip.Style
	FooterNewsBadge             lip.Style // the ✦ after the version while the changelog has unseen entries
	HelpTitle                   lip.Style
	HelpSection                 lip.Style
	HelpKey                     lip.Style
	HelpLabel                   lip.Style
	HelpUnavailable             lip.Style
	HelpTab                     lip.Style // an inactive tab name in the help's tab bar
	HelpTabActive               lip.Style // the selected tab name in the help's tab bar
	NewsTagAdded                lip.Style // the NEW tag of a What's new entry
	NewsTagChanged              lip.Style // the CHANGED tag
	NewsTagFixed                lip.Style // the FIX tag
	NewsTagFaster               lip.Style // the FASTER tag
	NewsTagRemoved              lip.Style // the REMOVED tag
	NewsMarker                  lip.Style // the ✦ on an unseen release and on the keys it introduces
	Header                      lip.Style
	HeaderStats                 lip.Style
	HeaderTitle                 lip.Style
	HeaderCountShown            lip.Style // visible-MR numerator in the filter bar
	HeaderCountTotal            lip.Style // "/total mrs" denominator and the "+N" overflow marker
	HeaderFilterBar             lip.Style // background strip behind the whole filter bar
	HeaderFilterReduce          lip.Style // exclusion segments: col×N, asg×N, rev×N, tkt×N
	HeaderSprint                lip.Style // active sprint name and time left, beside the filter bar
	HeaderFilterScope           lip.Style // scope segments the user toggles: me, sprint
	HeaderFilterSep             lip.Style // separator between filter-bar segments
	MRNumberBang                lip.Style
	PillApproved                lip.Style
	PillCommented               lip.Style
	PillNotStarted              lip.Style
	PillReReview                lip.Style
	PillRequestedChanges        lip.Style
	PopupBorder                 lip.Style
	ConfirmBorder               lip.Style
	ConfirmTitle                lip.Style
	ConfirmBody                 lip.Style
	ConfirmButton               lip.Style
	ConfirmButtonFocused        lip.Style
	PopupDivider                lip.Style
	PopupHint                   lip.Style
	PopupItem                   lip.Style
	PopupItemFocused            lip.Style
	PopupItemMarkerOff          lip.Style
	PopupItemMarkerOn           lip.Style
	PopupSection                lip.Style
	PopupSectionFocused         lip.Style
	PopupTitle                  lip.Style
	ScrollIndicator             lip.Style
	ReviewerName                lip.Style
	ApproverName                lip.Style
	PillBracket                 lip.Style
	CardFocusedBg               lip.Style // background-only style for filling focused card spaces
	CardTitleMergeable          lip.Style // card title when MR is in Approved column and GitLab says mergeable
	CardTitleBlocked            lip.Style // card title when MR is in Approved column but GitLab blocks merge
	DiffAdded                   lip.Style
	DiffRemoved                 lip.Style
	DiffHunkHeader              lip.Style
	DiffFileHeader              lip.Style
	DiffFileSelected            lip.Style
	DiffFileItem                lip.Style
	DiffSeparator               lip.Style
	LoadHeading                 lip.Style // load tree group heading
	LoadTotal                   lip.Style // load tree group total
	LoadMeta                    lip.Style // load tree supporting text: co-approvers, titles, header
	LoadNote                    lip.Style // load tree footnotes and the empty-state line
	LoadBucketS                 lip.Style
	LoadBucketM                 lip.Style
	LoadBucketL                 lip.Style
	LoadBucketXL                lip.Style
	LoadBucketUnknown           lip.Style
	LoadDraft                   lip.Style
	LoadMerged                  lip.Style
	LoadApproved                lip.Style
	LoadSelected                lip.Style     // the load view's selected MR line
	LoadSelectedInactive        lip.Style     // the selected MR line while the detail panel has focus
	LifetimeWarn                time.Duration // open-duration warning threshold
	LifetimeError               time.Duration // open-duration error threshold
}

// NewStyles builds the full style set from the given theme and dark-mode flag.
func NewStyles(th theme.Theme[ColorKey], isDark bool) Styles {
	c := func(key ColorKey) color.Color {
		return lip.Color(string(th.Resolve(key, isDark)))
	}

	confirmButton := lip.NewStyle().Padding(0, 3).Align(lip.Center) //nolint:mnd

	return Styles{
		Header: lip.NewStyle().
			Background(c(BgBase)),
		HeaderTitle: lip.NewStyle().
			Foreground(c(Accent)).
			Bold(true),
		HeaderStats: lip.NewStyle().
			Foreground(c(FgMedium)),
		HeaderFilterBar: lip.NewStyle().
			Background(c(BgElevated)),
		HeaderSprint: lip.NewStyle().
			Foreground(c(FgMedium)),
		HeaderFilterScope: lip.NewStyle().
			Foreground(c(Accent)).Bold(true),
		HeaderFilterReduce: lip.NewStyle().
			Foreground(c(Warning)),
		HeaderFilterSep: lip.NewStyle().
			Foreground(c(FgLow)),
		HeaderCountShown: lip.NewStyle().
			Foreground(c(FgHigh)).Bold(true),
		HeaderCountTotal: lip.NewStyle().
			Foreground(c(FgLow)),
		Footer: lip.NewStyle().
			Foreground(c(FgLow)),
		FooterKey: lip.NewStyle().
			Foreground(c(FgMedium)).Bold(true),
		FooterSep: lip.NewStyle().
			Foreground(c(FgLow)),
		FooterVersion: lip.NewStyle().
			Foreground(c(FgLow)),
		FooterUpdateBadge: lip.NewStyle().
			Foreground(c(Danger)).Bold(true),
		FooterNewsBadge: lip.NewStyle().
			Foreground(c(Accent)).Bold(true),
		HelpTitle:   lip.NewStyle().Bold(true).Foreground(c(Accent)),
		HelpSection: lip.NewStyle().Bold(true).Foreground(c(FgMedium)),
		HelpKey:     lip.NewStyle().Foreground(c(Accent)),
		HelpLabel:   lip.NewStyle().Foreground(c(FgHigh)),
		// HelpUnavailable dims a help row whose action is turned off.
		HelpUnavailable: lip.NewStyle().Foreground(c(FgLow)),
		HelpTab:         lip.NewStyle().Foreground(c(FgMedium)).Padding(0, 1),
		HelpTabActive:   lip.NewStyle().Foreground(c(Accent)).Bold(true).Underline(true).Padding(0, 1),
		NewsTagAdded:    lip.NewStyle().Foreground(c(Success)).Bold(true),
		NewsTagChanged:  lip.NewStyle().Foreground(c(Warning)).Bold(true),
		NewsTagFixed:    lip.NewStyle().Foreground(c(Info)).Bold(true),
		NewsTagFaster:   lip.NewStyle().Foreground(c(Accent)).Bold(true),
		NewsTagRemoved:  lip.NewStyle().Foreground(c(Danger)).Bold(true),
		NewsMarker:      lip.NewStyle().Foreground(c(Accent)).Bold(true),
		ColumnHeader:    lip.NewStyle().Bold(true).Padding(0, 1),
		ColumnBorder: lip.NewStyle().
			Border(lip.RoundedBorder()).BorderForeground(c(Border)),
		ColumnBorderFocused: lip.NewStyle().
			Border(lip.RoundedBorder()).BorderForeground(c(BorderFocus)),
		ColumnBorderFocusedInactive: lip.NewStyle().
			Border(lip.RoundedBorder()).BorderForeground(c(Border)),
		Card: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Border)).
			Padding(0, 1),
		CardFocused: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(BorderFocus)).
			Padding(0, 1),
		CardFocusedInactive: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Border)).
			Padding(0, 1),
		CardAttention: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Warning)).
			Padding(0, 1),
		CardTitle:            lip.NewStyle().Bold(true),
		CardAuthor:           lip.NewStyle().Foreground(c(Info)).Bold(true),
		CardMeta:             lip.NewStyle().Foreground(c(FgMedium)),
		PillNotStarted:       lip.NewStyle().Foreground(c(Warning)),
		PillCommented:        lip.NewStyle().Foreground(c(Info)),
		PillReReview:         lip.NewStyle().Foreground(c(Accent)),
		PillApproved:         lip.NewStyle().Foreground(c(Success)),
		PillRequestedChanges: lip.NewStyle().Foreground(c(Danger)),
		DurationUrgent:       lip.NewStyle().Foreground(c(Danger)).Bold(true),
		DurationWarning:      lip.NewStyle().Foreground(c(Warning)),
		DurationOk:           lip.NewStyle().Foreground(c(FgMedium)),
		EmptyColumn:          lip.NewStyle().Foreground(c(FgLow)).Italic(true),
		ErrorMsg:             lip.NewStyle().Foreground(c(Danger)).Bold(true),
		ScrollIndicator:      lip.NewStyle().Foreground(c(Accent)),
		DetailPanel: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Accent)).
			Padding(0, 1),
		DetailTitle:         lip.NewStyle().Bold(true).Foreground(c(FgHigh)),
		DetailSectionHeader: lip.NewStyle().Bold(true).Foreground(c(Accent)),
		DetailBody:          lip.NewStyle().Foreground(c(FgHigh)),
		DetailMeta:          lip.NewStyle().Foreground(c(FgMedium)),
		MRNumberBang:        lip.NewStyle().Foreground(c(Accent)).Bold(true),
		PopupBorder: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Accent)).
			Padding(0, 1),
		ConfirmBorder: lip.NewStyle().
			Border(lip.RoundedBorder()).
			BorderForeground(c(Accent)).
			Padding(1, 4), //nolint:mnd
		ConfirmTitle:         lip.NewStyle().Bold(true).Foreground(c(FgHigh)).Align(lip.Center),
		ConfirmBody:          lip.NewStyle().Foreground(c(FgMedium)).Align(lip.Center),
		ConfirmButton:        confirmButton.Foreground(c(FgHigh)).Background(c(BgOverlay)),
		ConfirmButtonFocused: confirmButton.Bold(true).Foreground(c(BgBase)).Background(c(Accent)),
		PopupDivider:         lip.NewStyle().Foreground(c(Border)),
		PopupTitle:           lip.NewStyle().Bold(true).Foreground(c(Accent)),
		PopupSection:         lip.NewStyle().Bold(true).Foreground(c(FgMedium)),
		PopupSectionFocused:  lip.NewStyle().Bold(true).Foreground(c(Accent)),
		PopupItem:            lip.NewStyle().Foreground(c(FgHigh)),
		PopupItemFocused:     lip.NewStyle().Foreground(c(FgHigh)).Background(c(BgElevated)).Bold(true),
		PopupItemMarkerOn:    lip.NewStyle().Foreground(c(Success)).Bold(true),
		PopupItemMarkerOff:   lip.NewStyle().Foreground(c(FgLow)),
		PopupHint:            lip.NewStyle().Foreground(c(FgLow)),
		ReviewerName:         lip.NewStyle().Foreground(c(FgMedium)),
		ApproverName:         lip.NewStyle().Foreground(c(ColorApprover)).Bold(true),
		PillBracket:          lip.NewStyle().Foreground(c(FgLow)),
		CardFocusedBg:        lip.NewStyle().Background(c(BgElevated)),
		CardTitleMergeable:   lip.NewStyle().Bold(true).Foreground(c(Success)),
		CardTitleBlocked:     lip.NewStyle().Bold(true).Foreground(c(Danger)),
		DiffAdded:            lip.NewStyle().Foreground(c(Success)),
		DiffRemoved:          lip.NewStyle().Foreground(c(Danger)),
		DiffHunkHeader:       lip.NewStyle().Foreground(c(Info)).Bold(true),
		DiffFileHeader:       lip.NewStyle().Foreground(c(FgMedium)).Bold(true),
		DiffFileSelected:     lip.NewStyle().Foreground(c(FgHigh)).Background(c(BgElevated)).Bold(true),
		DiffFileItem:         lip.NewStyle().Foreground(c(FgMedium)),
		DiffSeparator:        lip.NewStyle().Foreground(c(Border)),
		LoadHeading:          lip.NewStyle().Bold(true).Foreground(c(FgHigh)),
		LoadTotal:            lip.NewStyle().Bold(true).Foreground(c(Accent)),
		LoadMeta:             lip.NewStyle().Foreground(c(FgMedium)),
		LoadNote:             lip.NewStyle().Foreground(c(FgLow)).Italic(true),
		LoadBucketS:          lip.NewStyle().Foreground(c(Success)),
		LoadBucketM:          lip.NewStyle().Foreground(c(FgMedium)),
		LoadBucketL:          lip.NewStyle().Foreground(c(Warning)),
		LoadBucketXL:         lip.NewStyle().Foreground(c(Danger)).Bold(true),
		LoadBucketUnknown:    lip.NewStyle().Foreground(c(FgLow)),
		LoadDraft:            lip.NewStyle().Foreground(c(Warning)),
		LoadMerged:           lip.NewStyle().Foreground(c(Accent)),
		LoadApproved:         lip.NewStyle().Foreground(c(Success)),
		LoadSelected:         lip.NewStyle().Foreground(c(FgHigh)).Background(c(BgElevated)).Bold(true),
		LoadSelectedInactive: lip.NewStyle().Foreground(c(FgMedium)).Background(c(BgElevated)),
		LifetimeWarn:         3 * 24 * time.Hour,
		LifetimeError:        5 * 24 * time.Hour,
	}
}
