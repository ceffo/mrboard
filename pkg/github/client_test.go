package github

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	client := NewClient(Config{Owner: "ceffo", Repo: "mrboard"})
	client.http = srv.Client()
	client.baseURL = srv.URL
	return client
}

func TestListReleases_Success(t *testing.T) {
	var path string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.RequestURI()
		w.Write([]byte(`[
			{"tag_name":"v0.12.0","html_url":"https://github.com/ceffo/mrboard/releases/tag/v0.12.0",
			 "body":"### Added\n- A thing.","published_at":"2026-03-03T10:00:00Z"},
			{"tag_name":"v0.11.0","html_url":"u","body":"","published_at":"2026-02-01T10:00:00Z"}
		]`))
	})

	rels, err := c.ListReleases(t.Context())

	require.NoError(t, err)
	assert.Equal(t, "/repos/ceffo/mrboard/releases?per_page=30", path)
	require.Len(t, rels, 2)
	assert.Equal(t, "v0.12.0", rels[0].TagName)
	assert.Equal(t, "https://github.com/ceffo/mrboard/releases/tag/v0.12.0", rels[0].HTMLURL)
	assert.Equal(t, "### Added\n- A thing.", rels[0].Body)
	assert.Equal(t, time.Date(2026, 3, 3, 10, 0, 0, 0, time.UTC), rels[0].PublishedAt)
}

func TestListReleases_SkipsDraftsAndPrereleases(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`[
			{"tag_name":"v0.13.0-rc.1","prerelease":true},
			{"tag_name":"v0.13.0","draft":true},
			{"tag_name":"v0.12.0"}
		]`))
	})

	rels, err := c.ListReleases(t.Context())

	require.NoError(t, err)
	require.Len(t, rels, 1)
	assert.Equal(t, "v0.12.0", rels[0].TagName)
}

func TestListReleases_NotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	rels, err := c.ListReleases(t.Context())

	require.NoError(t, err)
	assert.Empty(t, rels)
}

func TestListReleases_ServerError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	_, err := c.ListReleases(t.Context())

	assert.Error(t, err)
}

func TestListReleases_MalformedJSON(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{not json`))
	})

	_, err := c.ListReleases(t.Context())

	assert.Error(t, err)
}
