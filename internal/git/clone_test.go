package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

// remote is a bare repo in a temp directory, and the checkout its commits are made in.
type remote struct {
	address string
	work    string
}

func newRemote(t *testing.T) remote {
	t.Helper()
	// The developer's own git config must not change what these tests see.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(name, "ng test")
	}
	for _, name := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(name, "ng@example.test")
	}
	root := t.TempDir()
	r := remote{address: filepath.Join(root, "brain.git"), work: filepath.Join(root, "work")}
	run(t, root, "init", "--quiet", "--bare", "--initial-branch=main", r.address)
	run(t, root, "clone", "--quiet", r.address, r.work)
	r.commit(t, "README.md", "the brain\n")
	return r
}

// commit adds one file to the remote and returns the new commit.
func (r remote) commit(t *testing.T, name, content string) string {
	t.Helper()
	commitFile(t, r.work, name, content)
	run(t, r.work, "push", "--quiet", "origin", "HEAD:main")
	return head(t, r.work)
}

func commitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, name), content)
	run(t, dir, "add", name)
	run(t, dir, "commit", "--quiet", "-m", "add "+name)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func head(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, result.Stderr)
	}
	return result.Stdout
}

func cloned(t *testing.T, r remote) (CLI, string) {
	t.Helper()
	git := New(command.Runner{})
	dir := filepath.Join(t.TempDir(), "share", "brain")
	if err := git.Clone(t.Context(), r.address, dir); err != nil {
		t.Fatalf("Clone: %v", err)
	}
	return git, dir
}

func TestClone_MakesACloneAtTheRemotesCommit(t *testing.T) {
	r := newRemote(t)

	git, dir := cloned(t, r)

	got, err := git.Head(t.Context(), dir)
	if err != nil {
		t.Fatalf("Head: %v", err)
	}
	if want := head(t, r.work); got != want {
		t.Errorf("head = %q, want the remote's %q", got, want)
	}
	info, err := os.Stat(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("the directory made to hold the clone has mode %o, want 700", mode)
	}
}

func TestClone_OfARepoThatIsNotThereFailsAndLeavesNothing(t *testing.T) {
	r := newRemote(t)
	dir := filepath.Join(t.TempDir(), "brain")

	err := New(command.Runner{}).Clone(t.Context(), r.address+".gone", dir)

	if err == nil {
		t.Error("Clone returned no error")
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("stat of the clone's directory = %v, want it not to exist", statErr)
	}
}

func TestClone_NeverLetsTheAddressBeReadAsAnOption(t *testing.T) {
	runner := &fakeRunner{}
	dir := filepath.Join(t.TempDir(), "brain")

	if err := New(runner).Clone(t.Context(), "--upload-pack=evil", dir); err != nil {
		t.Fatalf("Clone: %v", err)
	}

	if want := []string{"git", "clone", "--quiet", "--", "--upload-pack=evil", dir}; !slices.Equal(runner.ran, want) {
		t.Errorf("ran %q, want %q", runner.ran, want)
	}
}

func TestOrigin(t *testing.T) {
	r := newRemote(t)
	git, clone := cloned(t, r)
	empty := t.TempDir()
	files := t.TempDir()
	writeFile(t, filepath.Join(files, "notes.txt"), "mine")
	inside := filepath.Join(clone, "cards")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(inside, "card.md"), "a card")
	local := t.TempDir()
	run(t, local, "init", "--quiet")
	tests := []struct {
		name         string
		dir          string
		wantOrigin   string
		wantOccupied bool
	}{
		{name: "a missing directory holds nothing", dir: filepath.Join(empty, "gone")},
		{name: "an empty directory holds nothing", dir: empty},
		{name: "a clone has the address it was cloned from", dir: clone, wantOrigin: r.address, wantOccupied: true},
		{name: "a directory of other files is no clone", dir: files, wantOccupied: true},
		{name: "a file is no clone", dir: filepath.Join(files, "notes.txt"), wantOccupied: true},
		{name: "a folder inside a clone is not itself a clone", dir: inside, wantOccupied: true},
		{name: "a repo with no origin is no clone", dir: local, wantOccupied: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin, occupied, err := git.Origin(t.Context(), tt.dir)

			if err != nil {
				t.Fatalf("Origin: %v", err)
			}
			if origin != tt.wantOrigin || occupied != tt.wantOccupied {
				t.Errorf("origin = %q, occupied = %t, want %q and %t", origin, occupied, tt.wantOrigin, tt.wantOccupied)
			}
		})
	}
}

func TestFastForward_MovesTheCloneToWhatWasFetched(t *testing.T) {
	r := newRemote(t)
	git, dir := cloned(t, r)
	want := r.commit(t, "card.md", "a card\n")

	if err := git.Fetch(t.Context(), dir); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if err := git.FastForward(t.Context(), dir); err != nil {
		t.Fatalf("FastForward: %v", err)
	}

	if got := head(t, dir); got != want {
		t.Errorf("head = %q, want the remote's new commit %q", got, want)
	}
}

func TestFastForward_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, dir string)
	}{
		{name: "a local commit the remote does not have", change: func(t *testing.T, dir string) {
			t.Helper()
			commitFile(t, dir, "local.md", "mine\n")
		}},
		{name: "an uncommitted edit to a file the remote changed", change: func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "README.md"), "mine\n")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRemote(t)
			git, dir := cloned(t, r)
			tt.change(t, dir)
			before := head(t, dir)
			r.commit(t, "README.md", "the brain, edited\n")
			if err := git.Fetch(t.Context(), dir); err != nil {
				t.Fatalf("Fetch: %v", err)
			}

			err := git.FastForward(t.Context(), dir)

			if err == nil {
				t.Fatal("FastForward returned no error")
			}
			if strings.Contains(err.Error(), "hint:") {
				t.Errorf("error = %q, want git's reason and not its hint", err)
			}
			if got := head(t, dir); got != before {
				t.Errorf("head = %q, want it left at %q", got, before)
			}
		})
	}
}

type fakeRunner struct {
	ran []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (command.Result, error) {
	f.ran = append([]string{name}, args...)
	return command.Result{}, nil
}
