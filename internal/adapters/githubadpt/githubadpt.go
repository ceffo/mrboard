// Package githubadpt implements updatesvc.UpdateChecker using pkg/github.Client,
// with a disk cache (default TTL 24h) built on github.com/eko/gocache and
// pkg/diskstore.
package githubadpt

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/marshaler"
	"github.com/eko/gocache/lib/v4/store"
	"github.com/spf13/afero"

	"github.com/ceffo/mrboard/internal/domain/changelog"
	"github.com/ceffo/mrboard/internal/domain/service/updatesvc"
	"github.com/ceffo/mrboard/pkg/diskstore"
	pkggithub "github.com/ceffo/mrboard/pkg/github"
)

// releaseClient is the subset of pkg/github.Client used by this adapter.
// Defined as a local interface so tests can substitute a fake.
type releaseClient interface {
	ListReleases(ctx context.Context) ([]pkggithub.Release, error)
}

const releasesCacheKey = "releases"

// cachedRelease is one release as the disk cache keeps it: only what a check
// reads, in plain exported fields so the cache's encoder carries it.
type cachedRelease struct {
	Tag       string
	Published time.Time
	Body      string
}

// Config holds adapter-specific settings.
type Config struct {
	// FS is the filesystem the disk cache is written through. Production
	// callers pass afero.NewOsFs(); tests pass afero.NewMemMapFs() to avoid
	// touching disk.
	FS afero.Fs
	// CacheDir is the directory cache entries are written to. Callers must
	// supply an already-resolved path (e.g. config.XDGCacheDir()); this
	// package applies no platform-specific defaulting of its own.
	CacheDir string
	// TTL is the cache lifetime for the releases lookup. Zero or negative
	// disables caching. Kept long (default 24h): a new mrboard release ships
	// far less often than JIRA issue-type or sprint changes.
	TTL time.Duration
}

// GitHubAdapter implements updatesvc.UpdateChecker backed by a live GitHub
// client and a write-through disk cache.
type GitHubAdapter struct {
	client releaseClient
	cache  *marshaler.Marshaler
	cfg    Config
	logger *slog.Logger
}

// New returns a GitHubAdapter wired to the given client, config, and logger.
func New(client releaseClient, cfg Config, logger *slog.Logger) (*GitHubAdapter, error) {
	st, err := diskstore.New(diskstore.Config{FS: cfg.FS, Dir: cfg.CacheDir})
	if err != nil {
		return nil, fmt.Errorf("githubadpt: %w", err)
	}
	return &GitHubAdapter{
		client: client,
		cache:  marshaler.New(cache.New[any](st)),
		cfg:    cfg,
		logger: logger,
	}, nil
}

// CheckForUpdate implements updatesvc.UpdateChecker. currentVersion == "dev"
// (or anything else semver rejects) never calls the client and never reports
// an update available. opts.Force skips the cache read, so the returned Info
// reflects the live upstream state.
func (a *GitHubAdapter) CheckForUpdate(
	ctx context.Context,
	currentVersion string,
	opts updatesvc.CheckOptions,
) (updatesvc.Info, error) {
	current, ok := releaseVersion(currentVersion)
	if !ok {
		return updatesvc.Info{}, nil
	}

	var cached []cachedRelease
	if !opts.Force && a.getCache(ctx, &cached) {
		a.logger.Debug("githubadpt: cache hit", "releases", len(cached))
		return compare(current, cached), nil
	}

	releases, err := a.client.ListReleases(ctx)
	if err != nil {
		return updatesvc.Info{}, fmt.Errorf("githubadpt: list releases: %w", err)
	}
	if len(releases) == 0 {
		return updatesvc.Info{}, nil
	}

	fetched := make([]cachedRelease, len(releases))
	for i, r := range releases {
		fetched[i] = cachedRelease{Tag: r.TagName, Published: r.PublishedAt, Body: r.Body}
	}
	a.setCache(ctx, fetched)
	return compare(current, fetched), nil
}

// releaseVersion parses a running build's version, accepting only a plain
// vX.Y.Z release. goreleaser publishes nothing else, so any suffix means a
// locally built binary — `just build` stamps `git describe`, which appends a
// commit count and sha once the checkout has moved past the tag. Such a build
// has no meaningful upstream to compare against.
func releaseVersion(s string) (*semver.Version, bool) {
	v, err := semver.NewVersion(s)
	if err != nil || v.Prerelease() != "" || v.Metadata() != "" {
		return nil, false
	}
	return v, true
}

// compare reports the update state of the published releases against the
// running version. A tag semver cannot parse is skipped: an unreadable tag must
// never be treated as newer, and reporting it as the latest release would
// misdescribe it to a caller. With no readable tag at all the result is the zero
// Info.
func compare(current *semver.Version, releases []cachedRelease) updatesvc.Info {
	type parsed struct {
		version *semver.Version
		release cachedRelease
	}
	var readable []parsed
	for _, r := range releases {
		if v, err := semver.NewVersion(r.Tag); err == nil {
			readable = append(readable, parsed{v, r})
		}
	}
	if len(readable) == 0 {
		return updatesvc.Info{}
	}
	slices.SortFunc(readable, func(x, y parsed) int { return y.version.Compare(x.version) })

	info := updatesvc.Info{Latest: readable[0].release.Tag, Available: readable[0].version.GreaterThan(current)}
	for _, p := range readable {
		if !p.version.GreaterThan(current) {
			break
		}
		entries := changelog.ParseNotes(p.release.Body)
		if len(entries) == 0 {
			continue
		}
		info.Releases = append(info.Releases, changelog.Release{
			Version: p.release.Tag, Date: p.release.Published, Entries: entries,
		})
	}
	return info
}

// getCache reads the cached releases. A miss, an expired or corrupt entry, and
// caching disabled via cfg.TTL are all treated the same way: return false so
// the caller falls back to a live fetch.
func (a *GitHubAdapter) getCache(ctx context.Context, dest *[]cachedRelease) bool {
	if a.cfg.TTL <= 0 {
		return false
	}
	_, err := a.cache.Get(ctx, releasesCacheKey, dest)
	return err == nil
}

// setCache writes the releases to the disk cache, honoring cfg.TTL. Write
// failures are logged and otherwise ignored — the caller already has the live
// value in hand regardless of whether the cache write succeeds.
func (a *GitHubAdapter) setCache(ctx context.Context, releases []cachedRelease) {
	if a.cfg.TTL <= 0 {
		return
	}
	if err := a.cache.Set(ctx, releasesCacheKey, releases, store.WithExpiration(a.cfg.TTL)); err != nil {
		a.logger.Warn("githubadpt: cache write failed", "err", err)
	}
}
