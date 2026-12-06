package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRepo makes a git repository holding one released entry (tagged v0.1.0), one
// entry committed after the tag, and one entry git has never seen, then makes it
// the working directory, as the command expects to run from the repository root.
func newRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, "changes", name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	}

	runGit("init", "-q", "-b", "main")
	write("released.yml", "kind: added\ntext: A released change.\n")
	runGit("add", ".")
	runGit("commit", "-q", "-m", "feat: released")
	runGit("tag", "v0.1.0")
	write("committed.yml", "kind: fixed\ntext: A committed change.\n")
	runGit("add", ".")
	runGit("commit", "-q", "-m", "fix: committed")
	write("untracked.yml", "kind: faster\ntext: An untracked change.\n")
}

func runCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, &out)
	return out.String(), err
}

func TestNotesPrintsTheReleasesEntries(t *testing.T) {
	newRepo(t)

	out, err := runCmd(t, "--notes", "v0.1.0")

	require.NoError(t, err)
	assert.Equal(t, "### Added\n- A released change.\n", out)
}

func TestNotesForAReleaseWithoutEntriesSaysSo(t *testing.T) {
	newRepo(t)

	out, err := runCmd(t, "--notes", "v0.2.0")

	require.NoError(t, err)
	assert.Equal(t, "No user-facing changes.\n", out)
}

func TestUnreleasedPrintsEntriesNoTagContainsYet(t *testing.T) {
	newRepo(t)

	out, err := runCmd(t, "--unreleased")

	require.NoError(t, err)
	assert.Equal(t, "### Fixed\n- A committed change.\n\n### Faster\n- An untracked change.\n", out)
}

func TestUnreleasedWithNothingPending(t *testing.T) {
	newRepo(t)
	require.NoError(t, os.Remove(filepath.Join("changes", "committed.yml")))
	require.NoError(t, os.Remove(filepath.Join("changes", "untracked.yml")))

	out, err := runCmd(t, "--unreleased")

	require.NoError(t, err)
	assert.Equal(t, "No unreleased entries.\n", out)
}

func TestAnInvalidEntryFailsTheCommand(t *testing.T) {
	newRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join("changes", "bad.yml"), []byte("kind: nope\ntext: x\n"), 0o644))

	_, err := runCmd(t, "--unreleased")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad.yml")
}
