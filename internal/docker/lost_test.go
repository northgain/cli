// The read of what a removal loses runs only in ng-base, on Linux, and names GNU programs by their full paths.

//go:build linux

package docker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

func runLost(t *testing.T, most int, dir string) ng.RepoLost {
	t.Helper()
	read := ng.LostRead(dir, most)
	env := command.Options{Env: map[string]string{"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"}}
	printed, err := command.Runner{}.RunWithOptions(t.Context(), env, read[0], read[1:]...)
	if err != nil {
		t.Fatalf("the read failed: %v", printed.Explain(err))
	}
	lost, err := ng.ParseLost(printed.Stdout, ng.Clone{Repo: ng.Repo{Name: filepath.Base(dir)}, Dir: dir})
	if err != nil {
		t.Fatalf("ParseLost: %v", err)
	}
	return lost
}

func lostID(lost ng.RepoLost) string { return ng.LostOf(ng.Agent{}, []ng.RepoLost{lost}).ID }

func subjects(list ng.CloneList) []string {
	var found []string
	for _, name := range list.Names {
		_, subject, _ := strings.Cut(name, " ")
		found = append(found, subject)
	}
	return found
}

func TestLostRead_ACloneWithEverythingPushedLosesNothing(t *testing.T) {
	clone := cloned(t)
	gitIn(t, clone, "checkout", "-q", "-b", "feature")
	writeFile(t, filepath.Join(clone, "a.txt"), "two\n")
	gitIn(t, clone, "commit", "-q", "-am", "on feature")
	gitIn(t, clone, "push", "-q", "origin", "feature")
	writeFile(t, filepath.Join(clone, ".git", "info", "exclude"), "built\n")
	writeFile(t, filepath.Join(clone, "built"), "")

	if lost := ng.LostOf(ng.Agent{}, []ng.RepoLost{runLost(t, 1<<20, clone)}); len(lost.Repos) != 0 {
		t.Errorf("lost = %+v, want nothing", lost.Repos)
	}
}

func TestLostRead_ListsFilesStashesAndCommitsOnNoRemote(t *testing.T) {
	clone := cloned(t)
	gitIn(t, clone, "checkout", "-q", "-b", "feature")
	writeFile(t, filepath.Join(clone, "a.txt"), "two\n")
	gitIn(t, clone, "commit", "-q", "-am", "on a branch")
	gitIn(t, clone, "switch", "-q", "--detach", "main")
	writeFile(t, filepath.Join(clone, "a.txt"), "three\n")
	gitIn(t, clone, "commit", "-q", "-am", "on a detached HEAD")
	writeFile(t, filepath.Join(clone, "a.txt"), "set aside\n")
	gitIn(t, clone, "stash", "push", "-q", "-m", "half done")
	gitIn(t, clone, "rm", "-q", "a.txt")
	writeFile(t, filepath.Join(clone, "new file.txt"), "new\n")

	got := runLost(t, 1<<20, clone)

	if want := []string{"D  a.txt", "?? new file.txt"}; !slices.Equal(got.Files.Names, want) {
		t.Errorf("Files = %q, want %q", got.Files.Names, want)
	}
	if stashes := subjects(got.Stashes); len(stashes) != 1 || !strings.Contains(stashes[0], "half done") {
		t.Errorf("Stashes = %q, want the one", got.Stashes.Names)
	}
	if commits := slices.Sorted(slices.Values(subjects(got.Commits))); !slices.Equal(commits, []string{"on a branch", "on a detached HEAD"}) {
		t.Errorf("Commits = %q, want the two on no remote, and not the stash's own", got.Commits.Names)
	}
}

func TestLostRead_AFileWrittenAgainChangesTheIDAndAnotherReadDoesNot(t *testing.T) {
	clone := cloned(t)
	file := filepath.Join(clone, "notes.md")
	writeFile(t, file, "one\n")
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(file, stamp, stamp); err != nil {
		t.Fatal(err)
	}

	first, again := lostID(runLost(t, 1<<20, clone)), lostID(runLost(t, 1<<20, clone))
	writeFile(t, file, "two\n")
	changed := lostID(runLost(t, 1<<20, clone))

	if first != again || first == changed {
		t.Errorf("the IDs are %s, %s, then %s once the file changed; want only the last to differ", first, again, changed)
	}
}

func TestLostRead_AChangeTheListsDoNotShowChangesTheID(t *testing.T) {
	clone := cloned(t)
	nested := filepath.Join(clone, "nested", "deep")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, filepath.Join(clone, "nested"), "init", "-q")
	for _, name := range []string{"first.txt", "second.txt"} {
		writeFile(t, filepath.Join(clone, name), "")
	}
	tests := []struct{ name, file string }{
		{name: "a file past the cut", file: filepath.Join(clone, "second.txt")},
		{name: "a file in a repo inside the clone", file: filepath.Join(nested, "new.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := runLost(t, 14, clone)
			writeFile(t, tt.file, "changed\n")
			after := runLost(t, 14, clone)

			if !slices.Equal(before.Files.Names, after.Files.Names) || lostID(before) == lostID(after) {
				t.Errorf("the lists went from %q to %q with IDs %s and %s, want the same list and another ID", before.Files.Names, after.Files.Names, lostID(before), lostID(after))
			}
		})
	}
}

func TestLostRead_OtherStagedContentChangesTheID(t *testing.T) {
	clone := cloned(t)
	file := filepath.Join(clone, "staged.txt")
	stageAndDelete := func(content string) string {
		writeFile(t, file, content)
		gitIn(t, clone, "add", "staged.txt")
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		return lostID(runLost(t, 1<<20, clone))
	}

	if one, two := stageAndDelete("one\n"), stageAndDelete("two\n"); one == two {
		t.Errorf("both IDs are %s, want another one once other content is staged", one)
	}
}

func TestLostRead_ListsTheFilesOfALinkedWorktree(t *testing.T) {
	clone := cloned(t)
	tree := filepath.Join(t.TempDir(), "side & tree")
	gitIn(t, clone, "worktree", "add", "-q", "--detach", tree)
	writeFile(t, filepath.Join(tree, "a.txt"), "changed\n")

	got := runLost(t, 1<<20, clone)
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	gone := runLost(t, 1<<20, clone)

	if want := []string{" M " + tree + "/a.txt"}; !slices.Equal(got.Files.Names, want) || got.Files.Failed != "" {
		t.Errorf("Files = %+v, want %q", got.Files, want)
	}
	if !strings.Contains(gone.Files.Failed, "is not there to read") {
		t.Errorf("Files = %+v, want a worktree that is not there to be unknown, never clean", gone.Files)
	}
}

func TestLostRead_NeverReadsAsNothingLostWhenItCannotTell(t *testing.T) {
	clone := cloned(t)
	writeFile(t, filepath.Join(clone, "first.txt"), "")
	writeFile(t, filepath.Join(clone, "second.txt"), "")

	cut, noRepo := runLost(t, 14, clone), runLost(t, 1<<20, t.TempDir())

	if !cut.Files.Cut || !slices.Equal(cut.Files.Names, []string{"?? first.txt"}) {
		t.Errorf("Files = %+v, want first.txt alone and cut", cut.Files)
	}
	if noRepo.Files.Failed == "" || noRepo.Stashes.Failed == "" || noRepo.Commits.Failed == "" {
		t.Errorf("lost = %+v, want each part to say git failed", noRepo)
	}
}

func TestLostRead_AnEmptyRepoLosesNothing(t *testing.T) {
	empty := t.TempDir()
	gitIn(t, empty, "init", "-q")

	if lost := ng.LostOf(ng.Agent{}, []ng.RepoLost{runLost(t, 1<<20, empty)}); len(lost.Repos) != 0 {
		t.Errorf("lost = %+v, want nothing", lost.Repos)
	}
}
