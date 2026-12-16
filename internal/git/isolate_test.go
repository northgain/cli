package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

// gitLocalEnv names the repo git acts on. A git hook sets them, and a test that inherits one acts on that repo.
func gitLocalEnv() []string {
	return []string{
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
		"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
		"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE",
		"GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM",
	}
}

// TestMain clears them before any test runs, so a test that forgets isolateGit still cannot reach another repo.
func TestMain(m *testing.M) {
	for _, name := range gitLocalEnv() {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	m.Run()
}

// isolateGit leaves git with no repo, config or identity but the ones the test gives it.
func isolateGit(t *testing.T) {
	t.Helper()
	for _, name := range gitLocalEnv() {
		// Setenv is what puts the value back when the test ends.
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "ng test")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "ng@example.test")
	}
}

func TestIsolateGit_ClearsEveryVariableGitSaysNamesARepo(t *testing.T) {
	isolateGit(t)

	listed := strings.Fields(run(t, t.TempDir(), "rev-parse", "--local-env-vars"))

	for _, name := range listed {
		if !slices.Contains(gitLocalEnv(), name) {
			t.Errorf("git names %s as a variable that picks the repo, and isolateGit does not clear it", name)
		}
	}
}

func TestRealGit_NeverTouchesTheRepoItsEnvironmentNames(t *testing.T) {
	isolateGit(t)
	bystander := t.TempDir()
	run(t, bystander, "init", "--quiet", "--initial-branch=main")
	commitFile(t, bystander, "README.md", "not the brain\n")
	state := func() string {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(bystander, "README.md"))
		if err != nil {
			t.Fatal(err)
		}
		return run(t, bystander, "for-each-ref") + run(t, bystander, "status", "--porcelain") +
			run(t, bystander, "config", "--local", "--list") + string(content)
	}
	before := state()
	t.Setenv("GIT_DIR", filepath.Join(bystander, ".git"))
	t.Setenv("GIT_WORK_TREE", bystander)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(bystander, ".git", "index"))

	r := newRemote(t)
	git, dir := cloned(t, r)
	r.commit(t, "card.md", "a card\n")
	if err := git.Fetch(t.Context(), dir); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if _, err := git.FastForward(t.Context(), dir); err != nil {
		t.Fatalf("FastForward: %v", err)
	}
	if _, _, err := New(command.Runner{}).Origin(t.Context(), dir); err != nil {
		t.Fatalf("Origin: %v", err)
	}

	if after := state(); after != before {
		t.Errorf("the repo the environment named changed:\n%s\nwant it left as:\n%s", after, before)
	}
	if got, want := head(t, dir), head(t, r.work); got != want {
		t.Errorf("the clone is at %q, want the remote's %q", got, want)
	}
}
