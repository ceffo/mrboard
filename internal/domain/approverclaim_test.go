package domain

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func claim(id int64, approvers ...string) ApproverClaim {
	return ApproverClaim{ID: id, Approvers: NormalizeApprovers(approvers)}
}

func silent(id int64, approvers ...string) ApproverClaim {
	c := claim(id, approvers...)
	c.Silent = true
	return c
}

func released(id int64, approvers ...string) ApproverClaim {
	c := claim(id, approvers...)
	c.Released = true
	return c
}

func edited(id int64, approvers ...string) ApproverClaim {
	c := claim(id, approvers...)
	c.Source = ApproverChangedByMrboard
	return c
}

func TestApproverSetHash(t *testing.T) {
	assert.Equal(t, ApproverSetHash([]string{"a", "b"}), ApproverSetHash([]string{"b", "a", "a"}))
	assert.NotEqual(t, ApproverSetHash([]string{"a", "b"}), ApproverSetHash([]string{"a"}))
	assert.NotEmpty(t, ApproverSetHash(nil), "the empty set must not collide with the empty-string sentinel")
}

func TestApproverClaim_FormatParseRoundTrip(t *testing.T) {
	for name, in := range map[string]ApproverClaim{
		"announce": {Approvers: []string{testUsername, testOther}},
		"silent":   {Approvers: []string{testUsername}, Silent: true},
		"empty":    {},
		"released": {Approvers: []string{testUsername}, Released: true},
		"edited":   {Approvers: []string{testUsername}, Source: ApproverChangedByMrboard},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := ParseApproverClaim(FormatApproverClaim(in))
			require.True(t, ok)
			assert.Equal(t, in.Silent, got.Silent)
			assert.Equal(t, in.Released, got.Released)
			assert.Equal(t, in.Source, got.Source)
			assert.ElementsMatch(t, in.Approvers, got.Approvers)
		})
	}
}

func TestParseApproverClaim_FindsBlockInsideOtherText(t *testing.T) {
	body := "thanks!\n\n" + FormatApproverClaim(ApproverClaim{Approvers: []string{testUsername}}) + "\n\nlgtm"
	got, ok := ParseApproverClaim(body)
	require.True(t, ok)
	assert.Equal(t, []string{testUsername}, got.Approvers)
}

// releasedClaimPattern is the claim pattern of every mrboard release that
// reads v2 entries. A ledger is shared with those releases, so an entry written
// now must still be one block to them, with the same attributes.
var releasedClaimPattern = regexp.MustCompile(
	`(?s)<!-- mrboard:approvers-claim (v1|v2) released=(true|false) silent=(true|false) ` +
		`approvers=([A-Za-z0-9._,-]*) -->.*?<!-- /mrboard:approvers-claim -->`)

func TestFormatApproverClaim_EditorEntryIsReadByReleasedReaders(t *testing.T) {
	body := "note\n" + FormatApproverClaim(edited(0, testUsername, testOther)) + "\nafter"
	m := releasedClaimPattern.FindStringSubmatch(body)
	require.NotNil(t, m)
	assert.Equal(t, []string{"v2", "false", "false", testUsername + "," + testOther}, m[1:])
	assert.Contains(t, m[0], "mrboard:approvers-source editor", "the source line lies inside the block")
	assert.NotContains(t, m[0], "after")
}

func TestParseApproverClaim_Source(t *testing.T) {
	const head = "<!-- mrboard:approvers-claim v2 released=false silent=false approvers=a -->\n"
	const end = "<!-- /mrboard:approvers-claim -->"
	const line = "<!-- mrboard:approvers-source "
	for name, tt := range map[string]struct {
		body string
		want ApproverChangeSource
	}{
		"no source line":                {head + "x\n" + end, ApproverChangedElsewhere},
		"editor":                        {head + line + "editor -->\n" + end, ApproverChangedByMrboard},
		"unknown source":                {head + line + "robot -->\n" + end, ApproverChangedElsewhere},
		"source line outside the block": {head + end + "\n" + line + "editor -->", ApproverChangedElsewhere},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := ParseApproverClaim(tt.body)
			require.True(t, ok)
			assert.Equal(t, tt.want, got.Source)
		})
	}
}

func TestParseApproverClaim_RejectsMalformed(t *testing.T) {
	block := func(version, attrs string) string {
		return "<!-- mrboard:approvers-claim " + version + " " + attrs + " -->\n<!-- /mrboard:approvers-claim -->"
	}
	const goodAttrs = "released=false silent=false approvers=a"
	for name, body := range map[string]string{
		"plain comment": "looks good to me",
		"no end tag":    "<!-- mrboard:approvers-claim v1 " + goodAttrs + " -->\nx",
		"bad version":   block("v3", goodAttrs),
		"bad username":  block("v1", "released=false silent=false approvers=a b"),
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := ParseApproverClaim(body)
			assert.False(t, ok)
		})
	}
}

func TestFoldApproverClaims_EmptyLedger(t *testing.T) {
	st := FoldApproverClaims(nil)
	assert.True(t, st.Empty)
	assert.Empty(t, st.Announcers)
}

func TestFoldApproverClaims(t *testing.T) {
	tests := []struct {
		name   string
		claims []ApproverClaim
		want   []int64
	}{
		{"first claim announces", []ApproverClaim{claim(1, "a")}, []int64{1}},
		{
			"racing duplicates collapse to the lowest id",
			[]ApproverClaim{claim(1, "a"), claim(2, "a"), claim(3, "a")},
			[]int64{1},
		},
		{"unordered input is replayed by id", []ApproverClaim{claim(3, "a"), claim(1, "a")}, []int64{1}},
		{
			"A then B then A announces every change",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), claim(3, "a")},
			[]int64{1, 2, 3},
		},
		{
			"silent baseline then change announces the change",
			[]ApproverClaim{silent(1, "a"), claim(2, "b")},
			[]int64{2},
		},
		{
			"silent baseline then same set announces nothing",
			[]ApproverClaim{silent(1, "a"), claim(2, "a")},
			nil,
		},
		{
			"release lets the next observer announce the same set again",
			[]ApproverClaim{claim(1, "a"), released(2, "a"), claim(3, "a")},
			[]int64{1, 3},
		},
		{
			"a stale release is ignored once another set was announced",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), released(3, "a"), claim(4, "b")},
			[]int64{1, 2},
		},
		{
			"empty set is a state like any other",
			[]ApproverClaim{claim(1, "a"), claim(2)},
			[]int64{1, 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := make([]int64, 0)
			for id := range FoldApproverClaims(tt.claims).Announcers {
				got = append(got, id)
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

func TestFoldApproverClaims_ExposesRunningState(t *testing.T) {
	st := FoldApproverClaims([]ApproverClaim{claim(1, "a"), claim(2, "a", "b")})
	assert.False(t, st.Empty)
	assert.Equal(t, []string{"a", "b"}, st.Approvers)
	assert.False(t, st.Released)

	st = FoldApproverClaims([]ApproverClaim{claim(1, "a"), released(2, "a")})
	assert.True(t, st.Released)
}

func legacy(id int64, approvers ...string) ApproverClaim {
	c := claim(id, approvers...)
	c.Legacy = true
	return c
}

func TestFoldApproverClaims_Before(t *testing.T) {
	tests := []struct {
		name   string
		ledger []ApproverClaim
		id     int64
		want   ClaimBefore
	}{
		{"first entry has nothing before it", []ApproverClaim{claim(1, "a")}, 1, ClaimBefore{}},
		{
			"a change replaces the running set",
			[]ApproverClaim{claim(1, "a"), claim(2, "a", "b")},
			2,
			ClaimBefore{Approvers: []string{"a"}, Known: true},
		},
		{
			"a redundant entry does not move the running set",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), claim(3, "b"), claim(4, "c")},
			4,
			ClaimBefore{Approvers: []string{"b"}, Known: true},
		},
		{
			"a released set was never delivered, so its re-claim replaces the set before it",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), released(3, "b"), claim(4, "b")},
			4,
			ClaimBefore{Approvers: []string{"a"}, Known: true},
		},
		{
			"a different set claimed after a release replaces the last delivered set",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), released(3, "b"), claim(4, "c")},
			4,
			ClaimBefore{Approvers: []string{"a"}, Known: true},
		},
		{
			"a silent baseline is a known set",
			[]ApproverClaim{silent(1, "a"), claim(2, "b")},
			2,
			ClaimBefore{Approvers: []string{"a"}, Known: true},
		},
		{
			"a legacy set is not comparable",
			[]ApproverClaim{legacy(1, "a", "optional"), claim(2, "a", "b")},
			2,
			ClaimBefore{Approvers: []string{"a", "optional"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := FoldApproverClaims(tt.ledger)
			require.True(t, st.Announcers[tt.id])
			assert.Equal(t, tt.want, st.Before[tt.id])
		})
	}
}

func TestFoldApproverClaims_Source(t *testing.T) {
	tests := []struct {
		name   string
		ledger []ApproverClaim
		id     int64
		want   ApproverChangeSource
	}{
		{"an entry without a source line", []ApproverClaim{claim(1, "a"), claim(2, "b")}, 2, ApproverChangedElsewhere},
		{"the editor's entry wins", []ApproverClaim{claim(1, "a"), edited(2, "b")}, 2, ApproverChangedByMrboard},
		{
			"another instance's entry wins the race against the editor's",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), edited(3, "b")},
			2, ApproverChangedByMrboard,
		},
		{
			"the editor's entry was released and another instance re-claims the set",
			[]ApproverClaim{claim(1, "a"), edited(2, "b"), released(3, "b"), claim(4, "b")},
			4, ApproverChangedByMrboard,
		},
		{
			"a set the editor wrote earlier and that came back by hand",
			[]ApproverClaim{edited(1, "a"), claim(2, "b"), claim(3, "a")},
			3, ApproverChangedElsewhere,
		},
		{
			"an editor entry for another set does not leak into the run",
			[]ApproverClaim{claim(1, "a"), claim(2, "b"), edited(3, "c")},
			2, ApproverChangedElsewhere,
		},
		{
			"a stale release of the editor's set does not join a later run",
			[]ApproverClaim{edited(1, "a"), claim(2, "b"), released(3, "a"), claim(4, "a")},
			4, ApproverChangedElsewhere,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := FoldApproverClaims(tt.ledger)
			require.True(t, st.Announcers[tt.id])
			assert.Equal(t, tt.want, st.Source(tt.id))
		})
	}
}

func TestNewApproverChange(t *testing.T) {
	c := NewApproverChange([]string{"b", "a"}, []string{"c", "a", "c"}, ApproverChangedByMrboard)
	assert.Equal(t, []string{"c"}, c.Gained)
	assert.Equal(t, []string{"b"}, c.Lost)
	assert.Equal(t, ApproverChangedByMrboard, c.Source)
	assert.False(t, c.Empty())

	assert.True(t, NewApproverChange([]string{"a"}, []string{"a"}, ApproverChangedElsewhere).Empty())
	assert.Equal(t, []string{"a"}, NewApproverChange(nil, []string{"a"}, ApproverChangedElsewhere).Gained)
	assert.Equal(t, []string{"a"}, NewApproverChange([]string{"a"}, nil, ApproverChangedElsewhere).Lost)
}

func TestApproverClaim_PriorRoundTrip(t *testing.T) {
	for name, in := range map[string]ApproverClaim{
		"none":  {Approvers: []string{testUsername}},
		"empty": {Approvers: []string{testUsername}, HasPrior: true},
		"set":   {Approvers: []string{testUsername}, HasPrior: true, Prior: []string{testOther}},
	} {
		t.Run(name, func(t *testing.T) {
			body := FormatApproverClaim(in)
			got, ok := ParseApproverClaim(body)
			require.True(t, ok)
			assert.Equal(t, in, got)
			assert.Equal(t, body, releasedClaimPattern.FindString(body), "one block to released readers")
		})
	}
}

func TestApproversSince(t *testing.T) {
	at := func(when time.Time, approvers ...string) ApproverClaim {
		return ApproverClaim{Approvers: approvers, At: when}
	}
	first := func(when time.Time, prior []string, approvers ...string) ApproverClaim {
		c := at(when, approvers...)
		c.HasPrior, c.Prior = true, prior
		return c
	}
	release := at(evT2, testUsername)
	release.Released = true
	cases := []struct {
		name   string
		claims []ApproverClaim
		want   map[string]time.Time
	}{
		{"empty ledger", nil, map[string]time.Time{}},
		{"first entry without a prior set dates no one", []ApproverClaim{at(evT1, testUsername)}, map[string]time.Time{}},
		{
			"first entry dates those it added",
			[]ApproverClaim{first(evT1, []string{testOther}, testOther, testUsername)},
			map[string]time.Time{testUsername: evT1},
		},
		{
			"staying keeps the date, joining sets it",
			[]ApproverClaim{at(evT2, testUsername, testOther), first(evT1, nil, testUsername)},
			map[string]time.Time{testUsername: evT1, testOther: evT2},
		},
		{
			"leaving and coming back restarts it",
			[]ApproverClaim{first(evT1, nil, testUsername), at(evT2, testOther), at(evT3, testUsername)},
			map[string]time.Time{testUsername: evT3},
		},
		{
			"a released announcement is not a departure",
			[]ApproverClaim{first(evT1, nil, testUsername), release, at(evT3, testUsername)},
			map[string]time.Time{testUsername: evT1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ApproversSince(tc.claims))
		})
	}
}
