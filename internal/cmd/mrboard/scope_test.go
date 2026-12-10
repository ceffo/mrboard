package mrboardcmd

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/config"
	"github.com/ceffo/mrboard/internal/core"
	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
	"github.com/ceffo/mrboard/internal/domain/service/ticketsvc"
	ticketmocks "github.com/ceffo/mrboard/internal/domain/service/ticketsvc/mocks"
)

const (
	testScopeBoardID = 7
	testScopeTicket  = "OD-9"
)

// A state file written before the setting existed lists assigned MRs: it is on
// by default.
func TestFetchScope_AssignedMRsOnByDefault(t *testing.T) {
	req := fetchScopeOverrides{}.request(domain.AppState{})

	assert.True(t, req.includeAssignedMRs)
	assert.False(t, req.includeReviewerMRs)
}

func TestFetchScope_SavedSettingsAndOverrides(t *testing.T) {
	off, on := false, true
	state := domain.AppState{ExcludeAssignedMRs: true, IncludeReviewerMRs: true}

	saved := fetchScopeOverrides{}.request(state)
	overridden := fetchScopeOverrides{reviewerMRs: &off, assignedMRs: &on}.request(state)

	assert.False(t, saved.includeAssignedMRs)
	assert.True(t, saved.includeReviewerMRs)
	assert.True(t, overridden.includeAssignedMRs)
	assert.False(t, overridden.includeReviewerMRs)
}

func TestFetchMRs_PassesTheAssignedScope(t *testing.T) {
	m := newFetchMocks(t)
	m.src.EXPECT().FetchAll(mock.Anything, mrsvc.FetchOptions{IncludeAssignedMRs: true, Cold: true}).
		Return([]domain.MergeRequest{testOpenMR}, nil)

	_, _, err := fetchMRs(context.Background(), m.core, fetchRequest{includeAssignedMRs: true, cold: true})

	require.NoError(t, err)
}

func scopeSprintCore(t *testing.T) (*core.Core, *ticketmocks.MockTicketEnricher) {
	t.Helper()
	enricher := ticketmocks.NewMockTicketEnricher(t)
	c := &core.Core{TicketEnricher: enricher, Config: &config.AppConfig{}}
	c.Config.Jira.BoardID = testScopeBoardID
	return c, enricher
}

func TestSavedSprintKeys_SprintFilterOnReadsTheActiveSprint(t *testing.T) {
	c, enricher := scopeSprintCore(t)
	enricher.EXPECT().GetActiveSprint(mock.Anything, testScopeBoardID).
		Return(&ticketsvc.Sprint{IssueKeys: []string{testScopeTicket}}, nil)

	keys := savedSprintKeys(context.Background(), c, domain.AppState{SprintFilter: true}, &bytes.Buffer{})

	assert.Equal(t, map[string]bool{testScopeTicket: true}, keys)
}

func TestSavedSprintKeys_SprintFilterOffReadsNothing(t *testing.T) {
	c, _ := scopeSprintCore(t)

	assert.Nil(t, savedSprintKeys(context.Background(), c, domain.AppState{}, &bytes.Buffer{}))
}

// As on the board, a sprint that cannot be read leaves the filter inert rather
// than hiding every MR.
func TestSavedSprintKeys_ReadErrorWarnsAndFiltersNothing(t *testing.T) {
	c, enricher := scopeSprintCore(t)
	enricher.EXPECT().GetActiveSprint(mock.Anything, testScopeBoardID).Return(nil, errors.New("down"))
	var warn bytes.Buffer

	keys := savedSprintKeys(context.Background(), c, domain.AppState{SprintFilter: true}, &warn)

	assert.Nil(t, keys)
	assert.Contains(t, warn.String(), "sprint filter not applied")
}

func TestBoardFilterOptions_CarriesTheSavedSprintFilter(t *testing.T) {
	opts := boardFilterOptions(domain.AppState{SprintFilter: true}, domain.ViewAll, "", domain.NewTicketKeyMatcher(false))

	assert.True(t, opts.SprintFilter)
	assert.Nil(t, opts.SprintKeys, "the keys are the caller's to read")
}
