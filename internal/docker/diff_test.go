// The diff read runs only in ng-base, on Linux, and names GNU programs by their full paths.

//go:build linux

package docker

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	env := command.Options{Env: map[string]string{
		"GIT_AUTHOR_NAME": "a", "GIT_AUTHOR_EMAIL": "a@example.com", "GIT_COMMITTER_NAME": "a", "GIT_COMMITTER_EMAIL": "a@example.com",
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
	}}
	if result, err := (command.Runner{}).RunWithOptions(t.Context(), env, "git", append([]string{"-C", dir}, args...)...); err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), result.Explain(err))
	}
}

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// cloned is a clone of a remote whose default branch is main, holding one commit.
func cloned(t *testing.T) string {
	t.Helper()
	remote, clone := filepath.Join(t.TempDir(), "remote"), filepath.Join(t.TempDir(), "clone")
	gitIn(t, t.TempDir(), "init", "-q", "-b", "main", remote)
	writeFile(t, filepath.Join(remote, "a.txt"), "one\n")
	gitIn(t, remote, "add", "a.txt")
	gitIn(t, remote, "commit", "-q", "-m", "first")
	gitIn(t, t.TempDir(), "clone", "-q", remote, clone)
	return clone
}

func runDiff(t *testing.T, most int, dir string) ng.RepoDiff {
	t.Helper()
	read := ng.DiffRead(dir, most)
	env := command.Options{Env: map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"}}
	printed, err := command.Runner{}.RunWithOptions(t.Context(), env, read[0], read[1:]...)
	if err != nil {
		t.Fatalf("the diff read failed: %v", printed.Explain(err))
	}
	diff, err := ng.ParseDiff(printed.Stdout, ng.Clone{Repo: ng.Repo{Name: filepath.Base(dir)}, Dir: dir})
	if err != nil {
		t.Fatalf("ParseDiff: %v", err)
	}
	return diff
}

func TestDiffRead_SaysCommitsNotOnTheDefaultBranchChangesNotCommittedAndUntrackedFiles(t *testing.T) {
	clone := cloned(t)
	gitIn(t, clone, "checkout", "-q", "-b", "feature")
	writeFile(t, filepath.Join(clone, "a.txt"), "two\n")
	gitIn(t, clone, "commit", "-q", "-am", "on feature")
	gitIn(t, clone, "checkout", "-q", "-b", "other", "main")
	writeFile(t, filepath.Join(clone, "b.txt"), "b\n")
	gitIn(t, clone, "add", "b.txt")
	gitIn(t, clone, "commit", "-q", "-m", "on another branch")
	writeFile(t, filepath.Join(clone, "b.txt"), "changed\n")
	writeFile(t, filepath.Join(clone, "new file.txt"), "new\n")

	got := runDiff(t, 1<<20, clone)

	if got.Default != "main" {
		t.Errorf("Default = %q, want main", got.Default)
	}
	for _, subject := range []string{"on feature", "on another branch"} {
		if !strings.Contains(got.Commits.Text, subject) {
			t.Errorf("Commits = %q, want it to hold %q", got.Commits.Text, subject)
		}
	}
	if strings.Contains(got.Commits.Text, "first") {
		t.Errorf("Commits = %q, want none on main", got.Commits.Text)
	}
	if !strings.Contains(got.Uncommitted.Text, "+changed") {
		t.Errorf("Uncommitted = %q, want the change to b.txt", got.Uncommitted.Text)
	}
	if names := got.Untracked.Names; !reflect.DeepEqual(names, []string{"new file.txt"}) {
		t.Errorf("UntrackedNames = %q, want new file.txt", names)
	}
}

func TestDiffRead_CutsEachPartAtTheMostAndSaysSo(t *testing.T) {
	clone := cloned(t)
	writeFile(t, filepath.Join(clone, "a.txt"), strings.Repeat("long line\n", 100))
	writeFile(t, filepath.Join(clone, "first.txt"), "")
	writeFile(t, filepath.Join(clone, "second.txt"), "")

	got := runDiff(t, 12, clone)

	if !got.Uncommitted.Cut || len(got.Uncommitted.Text) != 12 || got.Uncommitted.Failed != "" {
		t.Errorf("Uncommitted = %+v, want 12 bytes, cut, and no failure", got.Uncommitted)
	}
	if !got.Untracked.Cut || !reflect.DeepEqual(got.Untracked.Names, []string{"first.txt"}) {
		t.Errorf("Untracked = %+v, want first.txt alone and cut", got.Untracked)
	}
	if got.Commits.Cut || got.Commits.Text != "" {
		t.Errorf("Commits = %+v, want none", got.Commits)
	}
}

func TestDiffRead_WritesNothingInTheRepo(t *testing.T) {
	clone := cloned(t)
	// A file whose times changed and whose content did not is one git refreshes the index for, when it may write it.
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(clone, "a.txt"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(clone, ".git", "index")
	before, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}

	runDiff(t, 1<<20, clone)

	after, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("the diff read rewrote the repo's index")
	}
}

func TestDiffRead_SaysWhatGitSaidOfARepoItCannotRead(t *testing.T) {
	got := runDiff(t, 1<<20, t.TempDir())

	if got.Commits.Failed == "" || got.Uncommitted.Failed == "" || got.Untracked.Failed == "" {
		t.Errorf("diff = %+v, want each part to say git failed", got)
	}
}

func TestDiffRead_SaysCommitsOnADetachedHead(t *testing.T) {
	clone := cloned(t)
	gitIn(t, clone, "switch", "-q", "--detach")
	writeFile(t, filepath.Join(clone, "b.txt"), "two\n")
	gitIn(t, clone, "add", "b.txt")
	gitIn(t, clone, "commit", "-q", "-m", "mid rebase")

	got := runDiff(t, 1<<20, clone)

	if !strings.Contains(got.Commits.Text, "mid rebase") {
		t.Errorf("Commits = %q, want the commit on the detached HEAD", got.Commits.Text)
	}
}
