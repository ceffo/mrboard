package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/domain"
	dmocks "github.com/ceffo/mrboard/internal/domain/mocks"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc/mocks"
)

// keyEsc names the escape key for keyPress.
const keyEsc = "esc"

// keyCtrlC is the ctrl+c key press.
var keyCtrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

// boardMR is a non-draft MR sharing a Jira key with siblingMR(…), so the
// reviewer editor has a siblings panel to show.
func boardMR() domain.MergeRequest {
	mr := focusedMR()
	mr.Phase = domain.PhaseNeedsReview
	return mr
}

// boardModel builds a board-state Model with boardMR focused and a notifier
// that fails the test on any call, unless the test sets an expectation.
func boardModel(t *testing.T) (Model, *dmocks.MockNotifier) {
	t.Helper()
	src := mocks.NewMockMergeRequestSource(t)
	notifier := dmocks.NewMockNotifier(t)
	m := New(context.Background(), &config.Config{}, src, noopStore{}, noopSnapshotStore{},
		notifier, nil, nil, nil, "dev", Options{})
	sibling := siblingMR(11)
	sibling.Phase = domain.PhaseNeedsReview
	next, _ := m.Update(FetchResultMsg{MRs: []domain.MergeRequest{boardMR(), sibling}})
	m = next.(Model)
	require.NotNil(t, m.focusedMR(), "the board must focus an MR on load")
	require.Equal(t, boardMR().Key(), m.focusedMR().Key(), "the board must focus the first MR")
	return m, notifier
}

// press sends one key to the model and returns the resulting model and cmd.
func press(t *testing.T, m Model, msg tea.KeyPressMsg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// flatten runs cmd, following batches, and returns every message produced.
func flatten(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, flatten(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func producesQuit(cmd tea.Cmd) bool {
	for _, msg := range flatten(cmd) {
		if _, ok := msg.(tea.QuitMsg); ok {
			return true
		}
	}
	return false
}

// settle feeds the messages cmd produces back into the model, as the runtime
// would, and reports whether any of them quit the program.
func settle(t *testing.T, m Model, cmd tea.Cmd) (Model, bool) {
	t.Helper()
	quit := false
	for _, msg := range flatten(cmd) {
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
			continue
		}
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m, quit
}

// --- n: confirm before notifying ---

func TestNotifyKey_AsksForConfirmationAndSendsNothing(t *testing.T) {
	m, _ := boardModel(t) // the notifier mock has no expectation: any Notify call fails the test

	m, cmd := press(t, m, keyPress("n"))

	assert.Nil(t, cmd, "n must not send anything by itself")
	require.NotNil(t, m.confirm, "n must open the confirm dialog")
	assert.Equal(t, overlayKindConfirm, m.overlay.active())
	body := ansi.Strip(m.confirm.render())
	assert.Contains(t, body, "!10")
	assert.Contains(t, body, boardMR().Title)
}

func TestNotifyConfirm_CancelDismissesWithNothingSent(t *testing.T) {
	for _, k := range []string{keyEsc, "n"} {
		t.Run(k, func(t *testing.T) {
			m, _ := boardModel(t) // no Notify expectation
			m, _ = press(t, m, keyPress("n"))

			m, cmd := press(t, m, keyPress(k))
			m, quit := settle(t, m, cmd)

			assert.False(t, quit)
			assert.Equal(t, overlayKindNone, m.overlay.active(), "cancel must dismiss the dialog")
		})
	}
}

func TestNotifyConfirm_YesSendsTheNotification(t *testing.T) {
	m, notifier := boardModel(t)
	notifier.EXPECT().Notify(mock.Anything, *m.focusedMR()).Return(nil).Once()
	m, _ = press(t, m, keyPress("n"))

	m, cmd := press(t, m, keyPress("y"))
	m, _ = settle(t, m, cmd) // the dialog's confirmation reaches the model and starts the send
	notifyCmd := func() tea.Cmd {
		for _, msg := range flatten(cmd) {
			if req, ok := msg.(notifyRequestedMsg); ok {
				_, send := m.Update(req)
				return send
			}
		}
		return nil
	}()

	require.NotNil(t, notifyCmd, "confirming must request the notification")
	assert.Equal(t, overlayKindNone, m.overlay.active())
	assert.Equal(t, NotifyResultMsg{}, flatten(notifyCmd)[0], "the send runs once and succeeds")
}

// --- q: asks before quitting, from everywhere ---

// layer opens one overlay or sub-view above the board.
type layer struct {
	name string
	open func(t *testing.T, m Model) Model
	// gone reports whether the layer is no longer open in the model.
	gone func(m Model) bool
}

func layers() []layer {
	viaKey := func(k string) func(t *testing.T, m Model) Model {
		return func(t *testing.T, m Model) Model {
			t.Helper()
			m, _ = press(t, m, keyPress(k))
			return m
		}
	}
	overlayGone := func(m Model) bool { return m.overlay.active() == overlayKindNone }
	return []layer{
		{"board", func(_ *testing.T, m Model) Model { return m }, func(Model) bool { return false }},
		{"details", viaKey("enter"), func(m Model) bool { return !m.showDetail }},
		{"diff view", viaKey("d"), overlayGone},
		{"settings", viaKey(","), overlayGone},
		{"reviewer editor", viaKey("a"), overlayGone},
		{"reviewer siblings", func(t *testing.T, m Model) Model {
			t.Helper()
			m, _ = press(t, m, keyPress("a"))
			m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			require.Equal(t, ReviewerSiblingsCtx, m.reviewerEditor.Context())
			return m
		}, overlayGone},
		{"batch preview", func(t *testing.T, m Model) Model {
			t.Helper()
			return openBatchPreview(m)
		}, func(m Model) bool { return m.overlay.active() != overlayKindBatchPreview }},
		{"review load", func(t *testing.T, m Model) Model {
			t.Helper()
			m.loadOpen = true
			return m
		}, func(m Model) bool { return !m.loadOpen }},
	}
}

func openBatchPreview(m Model) Model {
	next, _ := m.Update(BatchReviewerEditorPreviewMsg{
		Staged: []stagedReviewer{{Username: editorTestApprover}}, Siblings: []domain.MergeRequest{siblingMR(11)},
		FocusedMR: boardMR(),
	})
	return next.(Model)
}

func TestQ_OpensTheQuitDialogFromTheBoardAndEveryLayer(t *testing.T) {
	for _, l := range layers() {
		t.Run(l.name, func(t *testing.T) {
			m, _ := boardModel(t)
			m = l.open(t, m)

			m, cmd := press(t, m, keyPress("q"))

			assert.False(t, producesQuit(cmd), "q must ask first, not quit")
			require.NotNil(t, m.quitConfirm, "q must open the quit dialog")
			assert.Contains(t, ansi.Strip(m.View().Content), "Quit mrboard?")
			assert.False(t, l.gone(m), "the layer under the dialog must stay open")
		})
	}
}

func TestQuitDialog_CancelReturnsToTheLayerExactlyAsItWas(t *testing.T) {
	for _, l := range layers() {
		for _, k := range []string{keyEsc, "n"} {
			t.Run(l.name+"/"+k, func(t *testing.T) {
				m, _ := boardModel(t)
				m = l.open(t, m)
				m, _ = press(t, m, keyPress("q"))

				m, cmd := press(t, m, keyPress(k))
				m, quit := settle(t, m, cmd)

				assert.False(t, quit)
				assert.Nil(t, m.quitConfirm, "cancel must close the dialog")
				assert.False(t, l.gone(m), "cancel must leave the layer open")
			})
		}
	}
}

// TestQuitDialog_CancelKeepsTheLayersState pins that the dialog sits above the
// layer rather than replacing it: what the user had done in the layer survives.
func TestQuitDialog_CancelKeepsTheLayersState(t *testing.T) {
	cancel := func(t *testing.T, m Model) Model {
		t.Helper()
		m, _ = press(t, m, keyPress("q"))
		m, _ = press(t, m, keyPress(keyEsc))
		return m
	}

	t.Run("settings tab", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress(","))
		m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		before := m.settings.tab
		require.NotEqual(t, tabGeneral, before)

		m = cancel(t, m)

		assert.Equal(t, overlayKindSettings, m.overlay.active())
		assert.Equal(t, before, m.settings.tab)
	})
	t.Run("reviewer editor pending edit", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("a"))
		editor := m.reviewerEditor
		m, _ = press(t, m, keyPress("d")) // removes the staged reviewer
		before := len(editor.staged)
		require.Zero(t, before)

		m = cancel(t, m)

		assert.Equal(t, overlayKindReviewerEditor, m.overlay.active())
		assert.Same(t, editor, m.reviewerEditor)
		assert.Len(t, m.reviewerEditor.staged, before, "the unsaved edit must survive")
	})
	t.Run("batch preview cursor", func(t *testing.T) {
		m, _ := boardModel(t)
		m = openBatchPreview(m)
		m, _ = press(t, m, keyPress("down"))
		require.Equal(t, 1, m.batchPreview.cursor)

		m = cancel(t, m)

		assert.Equal(t, overlayKindBatchPreview, m.overlay.active())
		assert.Equal(t, 1, m.batchPreview.cursor)
	})
	t.Run("details panel", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("enter"))
		require.True(t, m.showDetail)

		m = cancel(t, m)

		assert.True(t, m.showDetail)
	})
}

func TestQuitDialog_YesQuitsAndCancelsTheInFlightFetch(t *testing.T) {
	for _, k := range []string{"y", "enter"} {
		t.Run(k, func(t *testing.T) {
			m, _ := boardModel(t)
			cancelled := false
			m.fetchCancel = func() { cancelled = true }
			m, _ = press(t, m, keyPress("q"))

			_, cmd := press(t, m, keyPress(k))

			assert.True(t, producesQuit(cmd))
			assert.True(t, cancelled, "quitting must cancel the in-flight fetch")
		})
	}
}

func TestQuitDialog_QIsInert(t *testing.T) {
	m, _ := boardModel(t)
	m, _ = press(t, m, keyPress("q"))

	m, cmd := press(t, m, keyPress("q"))

	assert.False(t, producesQuit(cmd))
	assert.NotNil(t, m.quitConfirm, "a second q must leave the dialog as it was")
}

func TestQ_IsInertWhileAnotherConfirmIsOpen(t *testing.T) {
	m, _ := boardModel(t) // the notifier has no expectation: nothing may be sent
	m, _ = press(t, m, keyPress("n"))
	require.NotNil(t, m.confirm)

	m, cmd := press(t, m, keyPress("q"))

	assert.False(t, producesQuit(cmd))
	assert.Nil(t, m.quitConfirm, "q must not stack a quit dialog on another confirm")
	assert.NotNil(t, m.confirm, "the open confirm stays")
	assert.Equal(t, overlayKindConfirm, m.overlay.active())
}

func TestQ_OpensTheQuitDialogWhileLoading(t *testing.T) {
	src := mocks.NewMockMergeRequestSource(t)
	m := New(context.Background(), &config.Config{}, src, noopStore{}, noopSnapshotStore{},
		nil, nil, nil, nil, "dev", Options{})

	m, cmd := press(t, m, keyPress("q"))

	assert.False(t, producesQuit(cmd))
	assert.NotNil(t, m.quitConfirm, "there is no board yet, but q must still be able to leave")
}

func TestCtrlC_QuitsImmediatelyFromAnywhere(t *testing.T) {
	for _, l := range layers() {
		t.Run(l.name, func(t *testing.T) {
			m, _ := boardModel(t)
			m = l.open(t, m)

			_, cmd := press(t, m, keyCtrlC)

			assert.True(t, producesQuit(cmd))
		})
	}
	t.Run("notify confirm", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("n"))

		_, cmd := press(t, m, keyCtrlC)

		assert.True(t, producesQuit(cmd))
	})
	t.Run("quit dialog", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("q"))

		_, cmd := press(t, m, keyCtrlC)

		assert.True(t, producesQuit(cmd))
	})
	t.Run("help modal", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("?"))
		require.True(t, m.showHelp)

		_, cmd := press(t, m, keyCtrlC)

		assert.True(t, producesQuit(cmd))
	})
}

func TestQ_TypesIntoTheReviewerSearch(t *testing.T) {
	m, _ := boardModel(t)
	m, _ = press(t, m, keyPress("a"))
	m, _ = press(t, m, keyPress("/"))
	require.Equal(t, ReviewerSearchCtx, m.reviewerEditor.Context())

	m, cmd := press(t, m, keyPress("q"))
	m, quit := settle(t, m, cmd)

	assert.False(t, quit)
	assert.Nil(t, m.quitConfirm, "q is text in the search, not a quit request")
	assert.Equal(t, overlayKindReviewerEditor, m.overlay.active())
	assert.Equal(t, "q", m.reviewerEditor.searchQuery)
}

// TestFooter_QuitIsShownWhereQuitsAndHiddenWhereInert pins the footer's
// truthfulness: the layers keep "q quit", the dialogs and the search do not.
func TestFooter_QuitIsShownWhereQuitsAndHiddenWhereInert(t *testing.T) {
	f := newFooterWidget(NewStyles(LoadThemeByName(""), true), newTestVersionWidget("v0.0.0"))
	footer := func(ctx *Context) string { return ansi.Strip(f.render([]*Context{BaseCtx, ctx})) }
	for _, ctx := range []*Context{
		BoardCtx, DetailCtx, LoadCtx, DiffViewCtx, SettingsCtx, ReviewerEditorCtx, ReviewerSiblingsCtx, BatchPreviewCtx,
	} {
		t.Run(ctx.Name(), func(t *testing.T) {
			assert.Contains(t, footer(ctx), "q quit")
			assert.False(t, ctx.binds("q"), "q belongs to the base context, not to a layer's close action")
		})
	}
	assert.NotContains(t, footer(ConfirmCtx), "quit", "q is inert in a confirm dialog")
	assert.NotContains(t, footer(ReviewerSearchCtx), "quit", "q is text in the search")
}

// --- hints are rendered from the keymap ---

func TestRenderHints_FooterFormatFromTheContext(t *testing.T) {
	got := renderHints(ReviewerSearchCtx)

	assert.Equal(t, "  ↑↓ move"+hintSep+"space select"+hintSep+"↵ add"+hintSep+"esc cancel", got)
}

func TestRenderHints_ListsEveryEnabledActionIncludingModalOnes(t *testing.T) {
	popups := []*Context{SettingsCtx, BatchPreviewCtx, ReviewerEditorCtx, ReviewerSiblingsCtx, ReviewerSearchCtx}
	for _, ctx := range popups {
		t.Run(ctx.Name(), func(t *testing.T) {
			hint := renderHints(ctx)
			grouped := map[*Action]bool{}
			for _, g := range ctx.groups {
				assert.Contains(t, hint, g.helpKey+" "+g.label)
				for _, member := range g.members {
					grouped[member] = true
				}
			}
			for _, a := range ctx.actions {
				if !grouped[a] {
					assert.Contains(t, hint, a.Help().Key+" "+a.Help().Desc, "%s hint is missing an action", ctx.Name())
				}
			}
		})
	}
}

func TestPopups_RenderTheirHintFromTheirContext(t *testing.T) {
	styles := NewStyles(LoadThemeByName("default"), true)

	t.Run("settings", func(t *testing.T) {
		assert.Contains(t, ansi.Strip(newTestSettingsWidget().render()), renderHints(SettingsCtx))
	})
	t.Run("batch preview", func(t *testing.T) {
		w := newBatchPreviewWidget(
			[]stagedReviewer{{Username: editorTestApprover}}, nil, []domain.MergeRequest{siblingMR(11)},
			boardMR(), nil, styles, DefaultBatchPreviewKeyMap)
		assert.Contains(t, ansi.Strip(w.render()), renderHints(BatchPreviewCtx))
	})
	t.Run("reviewer editor", func(t *testing.T) {
		w := newReviewerEditorWidget(context.Background(), boardMR(), []domain.MergeRequest{siblingMR(11)}, styles,
			DefaultReviewerEditorKeyMap, nil, nil, domain.NewTicketKeyMatcher(false))
		assert.Contains(t, ansi.Strip(w.render()), renderHints(ReviewerEditorCtx))

		_, _ = w.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		assert.Contains(t, ansi.Strip(w.render()), renderHints(ReviewerSiblingsCtx))

		_, _ = w.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		_, _ = w.Update(keyPress("/"))
		assert.Contains(t, ansi.Strip(w.render()), renderHints(ReviewerSearchCtx))
	})
}

// The dialogs open on the accept button; switching moves ↵ to Cancel, while y
// stays a direct yes whatever has focus.
func TestQuitDialog_EnterFollowsTheFocusedButton(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{
		{Code: tea.KeyLeft}, {Code: tea.KeyRight}, {Code: tea.KeyTab},
	} {
		t.Run(k.String(), func(t *testing.T) {
			m, _ := boardModel(t)
			m, _ = press(t, m, keyPress("q"))
			m, _ = press(t, m, k)

			m, cmd := press(t, m, keyPress("enter"))

			assert.False(t, producesQuit(cmd), "↵ on Cancel must not quit")
			assert.Nil(t, m.quitConfirm, "↵ on Cancel must close the dialog")
		})
	}
	t.Run("switching twice returns to quit", func(t *testing.T) {
		m, _ := boardModel(t)
		m, _ = press(t, m, keyPress("q"))
		m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
		m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})

		_, cmd := press(t, m, keyPress("enter"))

		assert.True(t, producesQuit(cmd))
	})
}

func TestNotifyConfirm_EnterOnCancelSendsNothing(t *testing.T) {
	m, _ := boardModel(t) // the notifier has no expectation: nothing may be sent
	m, _ = press(t, m, keyPress("n"))
	require.NotNil(t, m.confirm)
	m, _ = press(t, m, tea.KeyPressMsg{Code: tea.KeyTab})

	m, cmd := press(t, m, keyPress("enter"))
	m, _ = settle(t, m, cmd)

	assert.Equal(t, overlayKindNone, m.overlay.active())
}
