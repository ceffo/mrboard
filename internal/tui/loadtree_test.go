package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain"
	"github.com/ceffo/mrboard/internal/domain/service/mrsvc"
)

func loadLine(iid int, size int, approver string, approvers ...mrsvc.LoadApprover) mrsvc.LoadLine {
	return mrsvc.LoadLine{
		MR:        domain.MergeRequest{ProjectID: 1, IID: iid, ProjectPath: "g/repo", Title: "title"},
		Ticket:    testTicket,
		Size:      domain.ReviewSize{Known: true, Lines: size},
		Bucket:    domain.SizeBucketS,
		Approver:  approver,
		Approvers: approvers,
	}
}

const (
	testTicket = "T-1"
	testAda    = "ada"
	testBob    = "bob"
)

var testSprint = LoadSprint{
	Name:  "Sprint 7",
	Start: time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC),
	End:   time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC),
}

func TestRenderLoad_HeaderStatesMRsInScopeNotShown(t *testing.T) {
	load := mrsvc.Load{MRCount: 3, PopulationCount: 5, RemainingOnly: true}

	out := RenderLoad(load, testSprint, Styles{})

	assert.Contains(t, out, "Sprint 7 · Oct 12 – Oct 26 · 3 MRs in scope (of 5 in the sprint) · remaining only")
	assert.NotContains(t, out, "shown")
}

func TestRenderLoad_EmptyScopeIsStated(t *testing.T) {
	out := RenderLoad(mrsvc.Load{}, testSprint, Styles{})

	assert.Contains(t, out, "0 MRs in scope")
	assert.Contains(t, out, "No MRs in scope.")
}

func TestRenderLoad_PersonGroupingFootnotesDoubleCountingAndUnlistedMRs(t *testing.T) {
	ada := mrsvc.LoadApprover{Username: testAda, InTeam: true}
	bob := mrsvc.LoadApprover{Username: testBob, InTeam: true}
	l1 := loadLine(1, 100, testAda, ada, bob)
	l1a := loadLine(1, 100, testBob, ada, bob)
	load := mrsvc.Load{
		MRCount: 2, PopulationCount: 2,
		TeamTotal: mrsvc.LoadTotal{Lines: 100},
		Groups: []mrsvc.LoadGroup{
			{Key: testAda, Name: "Ada", Total: mrsvc.LoadTotal{Lines: 100}, Lines: []mrsvc.LoadLine{l1}},
			{Key: testBob, Name: "Bob", Total: mrsvc.LoadTotal{Lines: 100}, Lines: []mrsvc.LoadLine{l1a}},
		},
	}

	out := RenderLoad(load, testSprint, Styles{})

	assert.Contains(t, out, "Ada  100 lines")
	assert.Contains(t, out, "+bob")
	assert.Contains(t, out, "person loads add up to more than the team total (100 lines")
	assert.Contains(t, out, "1 MR is on no person line")
}

func TestRenderLoad_TicketGroupingListsApproversAndHasNoFootnotes(t *testing.T) {
	l := loadLine(4, 30, "", mrsvc.LoadApprover{Username: testAda, Approved: true}, mrsvc.LoadApprover{Username: testBob})
	load := mrsvc.Load{
		Group: mrsvc.LoadByTicket, MRCount: 1, PopulationCount: 1,
		TeamTotal: mrsvc.LoadTotal{Lines: 30, Partial: true},
		Groups: []mrsvc.LoadGroup{
			{Key: testTicket, Name: testTicket, Total: mrsvc.LoadTotal{Lines: 30, Partial: true}, Lines: []mrsvc.LoadLine{l}},
			{CatchAll: true},
		},
	}

	out := RenderLoad(load, testSprint, Styles{})

	assert.Contains(t, out, "T-1  30+ lines")
	assert.Contains(t, out, "repo!4")
	assert.Contains(t, out, "✓ada bob")
	assert.Contains(t, out, "(no ticket)  0 lines")
	assert.NotContains(t, out, "person loads")
}

func TestRenderLoad_ZeroStylesEmitNoEscapeCodes(t *testing.T) {
	l := loadLine(1, 10, testAda, mrsvc.LoadApprover{Username: testAda, InTeam: true})
	load := mrsvc.Load{
		MRCount: 1, PopulationCount: 1, TeamTotal: mrsvc.LoadTotal{Lines: 10},
		Groups: []mrsvc.LoadGroup{{Key: testAda, Name: "Ada", Total: mrsvc.LoadTotal{Lines: 10}, Lines: []mrsvc.LoadLine{l}}},
	}

	assert.NotContains(t, RenderLoad(load, testSprint, Styles{}), "\x1b[")
	assert.Contains(t, RenderLoad(load, testSprint, NewLoadStyles("", "dark")), "\x1b[")
}

// TestRenderLoad_ColumnsLineUpAcrossGroups checks every MR line starts each column at the
// same place, whatever group it sits in, and that the line names the MR's author.
func TestRenderLoad_ColumnsLineUpAcrossGroups(t *testing.T) {
	short := loadLine(1, 5, testAda, mrsvc.LoadApprover{Username: testAda, InTeam: true})
	short.MR.Author = testBob
	long := loadLine(12345, 123456, testBob,
		mrsvc.LoadApprover{Username: testAda, InTeam: true}, mrsvc.LoadApprover{Username: testBob, InTeam: true})
	long.MR.Author, long.Ticket, long.Bucket, long.Merged = "a-long-author", "LONG-1234", domain.SizeBucketXL, true
	for _, group := range []mrsvc.LoadGrouping{mrsvc.LoadByPerson, mrsvc.LoadByTicket} {
		load := mrsvc.Load{Group: group, MRCount: 2, PopulationCount: 2, Groups: []mrsvc.LoadGroup{
			{Key: "1", Name: "One", Lines: []mrsvc.LoadLine{short}},
			{Key: "2", Name: "Two", Lines: []mrsvc.LoadLine{long}},
		}}

		var lines []string
		for _, l := range strings.Split(RenderLoad(load, testSprint, Styles{}), "\n") {
			if strings.Contains(l, "repo!") {
				lines = append(lines, l)
			}
		}

		require.Len(t, lines, 2)
		assert.Contains(t, lines[0], "@"+testBob)
		assert.Contains(t, lines[1], "@a-long-author")
		for _, col := range []string{"@", "title"} {
			assert.Equal(t, strings.Index(lines[0], col), strings.Index(lines[1], col), "column %q", col)
		}
		assert.Equal(t, strings.Index(lines[0], " 5 ")+len(" 5"), strings.Index(lines[1], "123456")+len("123456"),
			"sizes are right-aligned")
	}
}
