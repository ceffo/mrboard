package changelogadpt

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/ceffo/mrboard/internal/domain/changelog"
)

var releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// GitTags asks the git repository at repoDir which release tag first contains
// each entry, and when each release tag was made.
//
// An entry belongs to the first tag containing the commit that added its file
// under dir. An entry whose file git has never committed has no commit, so no
// tag contains it. Pinned entries skip the lookup: their version wins anyway.
// The repository needs its tags and full history; a shallow clone attributes
// entries to the wrong tag.
func GitTags(ctx context.Context, repoDir, dir string, entries []changelog.Entry) (changelog.Tags, error) {
	dates, err := tagDates(ctx, repoDir)
	if err != nil {
		return changelog.Tags{}, err
	}
	tags := changelog.Tags{Containing: map[string]string{}, Dates: dates}
	for _, e := range entries {
		if e.Version != "" {
			continue
		}
		file := dir + "/" + e.ID + EntryExt
		out, err := git(ctx, repoDir, "log", "--diff-filter=A", "--format=%H", "--", file)
		if err != nil {
			return changelog.Tags{}, err
		}
		commits := strings.Fields(out)
		if len(commits) == 0 {
			continue
		}
		// git log lists newest first; the file was first added by the oldest commit.
		added := commits[len(commits)-1]
		out, err = git(ctx, repoDir, "tag", "--contains", added, "--sort=version:refname", "--list", "v*")
		if err != nil {
			return changelog.Tags{}, err
		}
		for _, tag := range strings.Fields(out) {
			if releaseTag.MatchString(tag) {
				tags.Containing[e.ID] = tag
				break
			}
		}
	}
	return tags, nil
}

func tagDates(ctx context.Context, repoDir string) (map[string]time.Time, error) {
	out, err := git(ctx, repoDir, "tag", "--list", "v*",
		"--format=%(refname:strip=2) %(creatordate:short)")
	if err != nil {
		return nil, err
	}
	dates := map[string]time.Time{}
	for _, line := range strings.Split(out, "\n") {
		tag, date, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !releaseTag.MatchString(tag) {
			continue
		}
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			return nil, fmt.Errorf("tag %s: date %q: %w", tag, date, err)
		}
		dates[tag] = d
	}
	return dates, nil
}

func git(ctx context.Context, repoDir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
