package changelog_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

func TestParseJSON_RoundTripsWhatRenderJSONWrites(t *testing.T) {
	data, err := changelog.RenderJSON(sampleReleases())
	require.NoError(t, err)

	got, err := changelog.ParseJSON(data)

	require.NoError(t, err)
	want := sampleReleases()
	for i := range want {
		for j := range want[i].Entries {
			want[i].Entries[j].ID = "" // entry IDs are build-time only and not in the bundle
		}
	}
	assert.Equal(t, want, got)
}

func TestParseJSON_EmptyInputIsAnEmptyChangelog(t *testing.T) {
	for _, in := range []string{"", "  \n"} {
		got, err := changelog.ParseJSON([]byte(in))

		require.NoError(t, err, "input %q", in)
		assert.Empty(t, got, "input %q", in)
	}
}

func TestParseJSON_RejectsUnknownKindsAndBrokenJSON(t *testing.T) {
	_, err := changelog.ParseJSON([]byte(`{"releases":[{"version":"v1.0.0","entries":[{"kind":"wat","text":"x"}]}]}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wat")

	_, err = changelog.ParseJSON([]byte(`{"releases":`))
	assert.Error(t, err)
}

func TestNormalizeVersion(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{v0360, v0360, true},
		{"0.36.0", v0360, true}, // goreleaser's {{.Version}} drops the v
		{"dev", "", false},
		{"", "", false},
		{v0360 + "-3-gabc1234", "", false},
		{v0360 + "-3-gabc1234-dirty", "", false},
		{v0360 + "-rc1", "", false},
		{"abc1234", "", false},
	}
	for _, tc := range cases {
		got, ok := changelog.NormalizeVersion(tc.in)

		assert.Equal(t, tc.ok, ok, "input %q", tc.in)
		assert.Equal(t, tc.want, got, "input %q", tc.in)
	}
}

func TestCompareVersions_OrdersNumericallyNotLexically(t *testing.T) {
	assert.Negative(t, changelog.CompareVersions(v020, v0100))
	assert.Positive(t, changelog.CompareVersions(v0100, v020))
	assert.Zero(t, changelog.CompareVersions(v0100, v0100))
	assert.Negative(t, changelog.CompareVersions(v0300, v100))
}

func TestCompareVersions_AnUnparseableVersionSortsBeforeEveryRelease(t *testing.T) {
	assert.Negative(t, changelog.CompareVersions("", v010))
	assert.Positive(t, changelog.CompareVersions(v010, ""))
	assert.Zero(t, changelog.CompareVersions("", ""))
}
