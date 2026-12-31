package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

type remote struct {
	address string
	work    string
}

func newRemote(t *testing.T) remote {
	t.Helper()
	isolateGit(t)
	root := t.TempDir()
	r := remote{address: filepath.Join(root, "brain.git"), work: filepath.Join(root, "work")}
	run(t, root, "init", "--quiet", "--bare", "--initial-branch=main", r.address)
	run(t, root, "clone", "--quiet", r.address, r.work)
	r.commit(t, "README.md", "the brain\n")
	return r
}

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
	opts := command.Options{Unset: localEnv()}
	result, err := command.Runner{}.RunWithOptions(t.Context(), opts, "git", append([]string{"-C", dir}, args...)...)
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
	for _, made := range []string{dir, filepath.Dir(dir)} {
		info, err := os.Stat(made)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o700 {
			t.Errorf("%s has mode %o, want 700", made, mode)
		}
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
	runner := &commandtest.Runner{}
	dir := filepath.Join(t.TempDir(), "brain")

	if err := New(runner).Clone(t.Context(), "--upload-pack=evil", dir); err != nil {
		t.Fatalf("Clone: %v", err)
	}

	if want := []string{"git", "clone", "--quiet", "--", "--upload-pack=evil"}; !slices.Equal(runner.Last().Command()[:len(runner.Last().Command())-1], want) {
		t.Errorf("ran %q, want it to start %q and end with the directory", runner.Last().Command(), want)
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
	worktree := filepath.Join(t.TempDir(), "worktree")
	run(t, clone, "worktree", "add", "--quiet", "--detach", worktree)
	tests := []struct {
		name         string
		dir          string
		wantOrigin   string
		wantOccupied bool
	}{
		{name: "a missing directory holds nothing", dir: filepath.Join(empty, "gone")},
		{name: "an empty directory holds nothing", dir: empty},
		{name: "a clone has the address it was cloned from", dir: clone, wantOrigin: r.address, wantOccupied: true},
		{name: "a worktree is not itself a clone", dir: worktree, wantOccupied: true},
		{name: "a directory of other files is no clone", dir: files, wantOccupied: true},
		{name: "a file is no clone", dir: filepath.Join(files, "notes.txt"), wantOccupied: true},
		{name: "a folder inside a clone is not itself a clone", dir: inside, wantOccupied: true},
		{name: "a repo with no origin is no clone", dir: local, wantOccupied: true},
		{name: "a mirror is no clone", dir: mirrored(t, r), wantOccupied: true},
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
	if refusal, err := git.FastForward(t.Context(), dir); err != nil || refusal != "" {
		t.Fatalf("FastForward: refusal %q, error %v", refusal, err)
	}

	if got := head(t, dir); got != want {
		t.Errorf("head = %q, want the remote's new commit %q", got, want)
	}
}

func TestFastForward_ChangesNothingWhenItCannot(t *testing.T) {
	edit := func(name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, name), "mine\n")
		}
	}
	tests := []struct {
		name string
		// upstream is the file the remote changes after the clone; the remote starts with README.md and guide.md.
		upstream    string
		change      func(t *testing.T, dir string)
		wantRefusal bool
		wantNamed   string
	}{
		{name: "a local commit the remote does not have is in the way", upstream: "README.md", wantRefusal: true, change: func(t *testing.T, dir string) {
			t.Helper()
			commitFile(t, dir, "local.md", "mine\n")
		}},
		{name: "an uncommitted edit to a file the remote changed is in the way, and is named", upstream: "README.md", wantRefusal: true, wantNamed: "README.md", change: edit("README.md")},
		{name: "a staged edit to a file the remote changed is in the way", upstream: "README.md", wantRefusal: true, change: func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "README.md"), "mine\n")
			run(t, dir, "add", "README.md")
		}},
		{name: "an edit that is staged and undone in the checkout is in the way", upstream: "README.md", wantRefusal: true, change: func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "README.md"), "mine\n")
			run(t, dir, "add", "README.md")
			writeFile(t, filepath.Join(dir, "README.md"), "the brain\n")
		}},
		{name: "a local rename of a file the remote changed is in the way", upstream: "README.md", wantRefusal: true, change: func(t *testing.T, dir string) {
			t.Helper()
			run(t, dir, "mv", "README.md", "ABOUT.md")
		}},
		{name: "a checkout that is on no branch is a failure, not local work", upstream: "README.md", change: func(t *testing.T, dir string) {
			t.Helper()
			run(t, dir, "checkout", "--quiet", "--detach")
		}},
		{name: "a locked index is a failure, not local work", upstream: "README.md", change: func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, ".git", "index.lock"), "")
		}},
		{name: "a locked index beside an edit to a file the remote left alone is a failure, not local work", upstream: "README.md", change: func(t *testing.T, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "guide.md"), "mine\n")
			writeFile(t, filepath.Join(dir, ".git", "index.lock"), "")
		}},
		{name: "a new file the remote also adds is a failure that names it, since no rebase fixes it", upstream: "card.md", wantNamed: "card.md", change: edit("card.md")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRemote(t)
			r.commit(t, "guide.md", "a guide\n")
			git, dir := cloned(t, r)
			tt.change(t, dir)
			before := head(t, dir)
			r.commit(t, tt.upstream, "changed upstream\n")
			if err := git.Fetch(t.Context(), dir); err != nil {
				t.Fatalf("Fetch: %v", err)
			}

			refusal, err := git.FastForward(t.Context(), dir)

			said := refusal
			if tt.wantRefusal && (refusal == "" || err != nil) {
				t.Errorf("refusal = %q, error = %v, want a refusal and no error", refusal, err)
			}
			if !tt.wantRefusal {
				if refusal != "" || err == nil {
					t.Fatalf("refusal = %q, error = %v, want an error and no refusal", refusal, err)
				}
				said = err.Error()
			}
			if !strings.Contains(said, tt.wantNamed) {
				t.Errorf("git said %q, want it to name %q", said, tt.wantNamed)
			}
			if strings.Contains(refusal, "hint:") || strings.Contains(refusal, "\n") {
				t.Errorf("refusal = %q, want git's reason on one line and not its hint", refusal)
			}
			if got := head(t, dir); got != before {
				t.Errorf("head = %q, want it left at %q", got, before)
			}
		})
	}
}

func TestFastForward_CancelledWhileLookingForLocalWorkIsCancelled(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.InOrder(
		commandtest.Response{Err: &command.ExitError{Name: "git", Code: 1}},
		commandtest.Response{Err: context.Canceled},
	)}

	_, err := New(runner).FastForward(t.Context(), "/srv/brain")

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestClone_CutShortLeavesNoCloneBehind(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "brain")

	err := New(dyingRunner{}).Clone(t.Context(), "https://example.test/brain.git", dir)

	if err == nil {
		t.Error("Clone returned no error")
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Errorf("%d entries were left beside the clone, want none", len(entries))
	}
}

func TestClone_ThroughALinkLeavesTheLinkAndFillsWhereItPoints(t *testing.T) {
	r := newRemote(t)
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "brain")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := New(command.Runner{}).Clone(t.Context(), r.address, link); err != nil {
		t.Fatalf("Clone: %v", err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is now %v (%v), want it still a link", info, err)
	}
	if got, want := head(t, target), head(t, r.work); got != want {
		t.Errorf("head where the link points = %q, want the remote's %q", got, want)
	}
}

func TestClone_IntoAnEmptyDirectoryThatIsThere(t *testing.T) {
	r := newRemote(t)
	dir := t.TempDir()

	if err := New(command.Runner{}).Clone(t.Context(), r.address, dir); err != nil {
		t.Fatalf("Clone: %v", err)
	}

	if got, want := head(t, dir), head(t, r.work); got != want {
		t.Errorf("head = %q, want the remote's %q", got, want)
	}
}

type dyingRunner struct{}

func (dyingRunner) RunWithOptions(_ context.Context, _ command.Options, _ string, args ...string) (command.Result, error) {
	target := args[len(args)-1]
	if err := os.MkdirAll(filepath.Join(target, ".git"), 0o700); err != nil {
		return command.Result{}, fmt.Errorf("fake a clone cut short: %w", err)
	}
	return command.Result{}, context.Canceled
}

func TestCheckoutOrigin(t *testing.T) {
	r := newRemote(t)
	git, clone := cloned(t, r)
	worktree := filepath.Join(t.TempDir(), "worktree")
	run(t, clone, "worktree", "add", "--quiet", "--detach", worktree)
	inside := filepath.Join(clone, "cards")
	if err := os.Mkdir(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(inside, "card.md"), "a card")
	tests := []struct {
		name       string
		dir        string
		wantOrigin string
	}{
		{name: "a clone has the address it was cloned from", dir: clone, wantOrigin: r.address},
		{name: "a worktree has the address its clone came from", dir: worktree, wantOrigin: r.address},
		{name: "a folder inside a clone has none", dir: inside},
		{name: "a mirror has none", dir: mirrored(t, r)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin, occupied, err := git.CheckoutOrigin(t.Context(), tt.dir)

			if err != nil {
				t.Fatalf("CheckoutOrigin: %v", err)
			}
			if origin != tt.wantOrigin || !occupied {
				t.Errorf("origin = %q, occupied = %t, want %q and true", origin, occupied, tt.wantOrigin)
			}
		})
	}
}

func TestOrigin_ReturnsAFailureItCannotExplain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "notes.txt"), "mine")
	tests := []struct {
		name   string
		runner *commandtest.Runner
	}{
		{name: "git is not installed", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{}, command.ErrNotFound)}},
		{name: "git cannot read the clone's config", runner: &commandtest.Runner{Reply: commandtest.InOrder(
			commandtest.Response{Result: command.Result{Stdout: ".git\nfalse\n"}},
			commandtest.Response{Result: command.Result{Stderr: "fatal: bad config line 3\n"}, Err: &command.ExitError{Name: "git", Code: 128}},
		)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := New(tt.runner).Origin(t.Context(), dir)

			if err == nil {
				t.Error("Origin returned no error")
			}
		})
	}
}

func TestHead_FailureCarriesGitsOwnComplaint(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "fatal: Needed a single revision\n"}, &command.ExitError{Name: "git", Code: 128})}

	_, err := New(runner).Head(t.Context(), "/srv/brain")

	if err == nil || !strings.Contains(err.Error(), "fatal: Needed a single revision") {
		t.Errorf("error = %v, want git's complaint", err)
	}
}

func TestFetch_ThatCannotStartGitKeepsTheCause(t *testing.T) {
	err := New(&commandtest.Runner{Reply: commandtest.Always(command.Result{}, command.ErrNotFound)}).Fetch(t.Context(), "/srv/brain")

	if !errors.Is(err, command.ErrNotFound) {
		t.Errorf("error = %v, want command.ErrNotFound", err)
	}
}

func mirrored(t *testing.T, r remote) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repos", "example.test", "team", "brain.git")
	if err := New(command.Runner{}).Mirror(t.Context(), r.address, dir); err != nil {
		t.Fatalf("Mirror: %v", err)
	}
	return dir
}

func TestMirrorOrigin(t *testing.T) {
	r := newRemote(t)
	git, clone := cloned(t, r)
	mirror := mirrored(t, r)
	tests := []struct {
		name         string
		dir          string
		wantOrigin   string
		wantOccupied bool
	}{
		{name: "a missing directory holds nothing", dir: filepath.Join(t.TempDir(), "gone")},
		{name: "a mirror has the address it was made from", dir: mirror, wantOrigin: r.address, wantOccupied: true},
		{name: "a clone with a checkout is no mirror", dir: clone, wantOccupied: true},
		{name: "the git directory of a clone with a checkout is no mirror", dir: filepath.Join(clone, ".git"), wantOccupied: true},
		{name: "a folder inside a mirror is not itself a mirror", dir: filepath.Join(mirror, "refs"), wantOccupied: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin, occupied, err := git.MirrorOrigin(t.Context(), tt.dir)

			if err != nil {
				t.Fatalf("MirrorOrigin: %v", err)
			}
			if origin != tt.wantOrigin || occupied != tt.wantOccupied {
				t.Errorf("origin = %q, occupied = %t, want %q and %t", origin, occupied, tt.wantOrigin, tt.wantOccupied)
			}
		})
	}
}

func TestMirror_HoldsEveryBranchAndFetchKeepsItInStep(t *testing.T) {
	r := newRemote(t)
	run(t, r.work, "push", "--quiet", "origin", "HEAD:old")
	mirror := mirrored(t, r)
	newest := r.commit(t, "card.md", "a card\n")
	run(t, r.work, "push", "--quiet", "origin", "HEAD:new", ":old")

	if err := New(command.Runner{}).Fetch(t.Context(), mirror); err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	branches := strings.Fields(run(t, mirror, "for-each-ref", "--format=%(refname:short) %(objectname)", "refs/heads"))
	if want := []string{"main", newest, "new", newest}; !slices.Equal(branches, want) {
		t.Errorf("branches = %q, want main and new at %s, and old gone", branches, newest)
	}
	if bare := strings.TrimSpace(run(t, mirror, "rev-parse", "--is-bare-repository")); bare != "true" {
		t.Errorf("is bare = %q, want true", bare)
	}
}

func TestCheckoutOrigin_GitRefusingTheCheckoutIsAnError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".git"), "gitdir: /elsewhere")
	runner := &commandtest.Runner{Reply: commandtest.Always(
		command.Result{Stderr: "fatal: detected dubious ownership in repository at '" + dir + "'\n"},
		&command.ExitError{Name: "git", Code: 128},
	)}

	_, _, err := New(runner).CheckoutOrigin(t.Context(), dir)

	if err == nil || !strings.Contains(err.Error(), "dubious ownership") {
		t.Errorf("CheckoutOrigin error = %v, want git's complaint", err)
	}
}
