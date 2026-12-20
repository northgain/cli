package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command/commandtest"
)

// TestMain clears the variables that pick a repo, so a test that starts git by hand cannot reach another repo.
func TestMain(m *testing.M) {
	for _, name := range localEnv() {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	m.Run()
}

// isolateGit leaves git with no repo, config or identity but the ones the test gives it.
func isolateGit(t *testing.T) {
	t.Helper()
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

func TestLocalEnv_NamesEveryVariableGitSaysPicksTheRepo(t *testing.T) {
	isolateGit(t)

	listed := strings.Fields(run(t, t.TempDir(), "rev-parse", "--local-env-vars"))

	for _, name := range listed {
		if !slices.Contains(localEnv(), name) {
			t.Errorf("git names %s as a variable that picks the repo, and localEnv does not", name)
		}
	}
}

func TestCLI_RunsGitWithNoPasswordPrompt(t *testing.T) {
	runner := &commandtest.Runner{}
	git := New(runner)

	if err := git.Fetch(t.Context(), "/srv/brain"); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if _, err := git.Head(t.Context(), "/srv/brain"); err != nil {
		t.Fatalf("Head: %v", err)
	}

	if len(runner.Calls) != 2 {
		t.Fatalf("git ran %d times, want 2", len(runner.Calls))
	}
	for _, call := range runner.Calls {
		opts := call.Options
		if opts.Env["GIT_TERMINAL_PROMPT"] != "0" {
			t.Errorf("env = %v, want GIT_TERMINAL_PROMPT=0", opts.Env)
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
	r := newRemote(t)
	git, dir := cloned(t, r)
	r.commit(t, "card.md", "a card\n")
	before := state()
	t.Setenv("GIT_DIR", filepath.Join(bystander, ".git"))
	t.Setenv("GIT_WORK_TREE", bystander)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(bystander, ".git", "index"))

	if err := git.Clone(t.Context(), r.address, filepath.Join(t.TempDir(), "brain")); err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if err := git.Fetch(t.Context(), dir); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if _, err := git.FastForward(t.Context(), dir); err != nil {
		t.Fatalf("FastForward: %v", err)
	}
	origin, _, err := git.Origin(t.Context(), dir)
	if err != nil {
		t.Fatalf("Origin: %v", err)
	}

	if origin != r.address {
		t.Errorf("origin = %q, want the clone's %q", origin, r.address)
	}
	if after := state(); after != before {
		t.Errorf("the repo the environment named changed:\n%s\nwant it left as:\n%s", after, before)
	}
	if got, want := head(t, dir), head(t, r.work); got != want {
		t.Errorf("the clone is at %q, want the remote's %q", got, want)
	}
}
