package brain

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

const (
	repo = "https://example.test/northgain/brain.git"
	dir  = "/home/dev/.local/share/ng/brain"
)

type fakeGit struct {
	// occupied with no origin is a directory that is no clone.
	origin   string
	occupied bool
	head     string
	remote   string
	refusal  string
	// failing is the one step that fails, with failure.
	failing string
	failure error
	calls   []string
}

func (f *fakeGit) fail(step string) error {
	if f.failing == step {
		return f.failure
	}
	return nil
}

func (f *fakeGit) Origin(context.Context, string) (string, bool, error) {
	return f.origin, f.occupied, f.fail("origin")
}

func (f *fakeGit) Clone(_ context.Context, repo, _ string) error {
	f.calls = append(f.calls, "clone")
	if err := f.fail("clone"); err != nil {
		return err
	}
	f.origin, f.occupied, f.head = repo, true, f.remote
	return nil
}

func (f *fakeGit) Fetch(context.Context, string) error {
	f.calls = append(f.calls, "fetch")
	return f.fail("fetch")
}

func (f *fakeGit) FastForward(context.Context, string) (string, error) {
	f.calls = append(f.calls, "fast-forward")
	if err := f.fail("fast-forward"); err != nil || f.refusal != "" {
		return f.refusal, err
	}
	f.head = f.remote
	return "", nil
}

func (f *fakeGit) Head(context.Context, string) (string, error) {
	return f.head, f.fail("head")
}

func TestSync_ClonesWhenTheDirectoryIsMissing(t *testing.T) {
	git := &fakeGit{remote: "aaa111"}

	got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (SyncResult{Repo: repo, Dir: dir, Cloned: true, After: "aaa111"}); !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if want := []string{"clone"}; !slices.Equal(git.calls, want) {
		t.Errorf("git was asked to %q, want %q", git.calls, want)
	}
}

func TestSync_FetchesAndFastForwardsAClone(t *testing.T) {
	git := &fakeGit{origin: repo, occupied: true, head: "aaa111", remote: "bbb222"}

	got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (SyncResult{Repo: repo, Dir: dir, Before: "aaa111", After: "bbb222"}); !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if want := []string{"fetch", "fast-forward"}; !slices.Equal(git.calls, want) {
		t.Errorf("git was asked to %q, want %q", git.calls, want)
	}
}

func TestSync_SecondRunChangesNothing(t *testing.T) {
	git := &fakeGit{remote: "aaa111"}
	sync := Sync{Git: git}
	if _, err := sync.Run(t.Context(), SyncInput{Repo: repo, Dir: dir}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	got, err := sync.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if want := (SyncResult{Repo: repo, Dir: dir, Before: "aaa111", After: "aaa111"}); !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if want := []string{"clone", "fetch", "fast-forward"}; !slices.Equal(git.calls, want) {
		t.Errorf("git was asked to %q, want one clone and then %q", git.calls, want[1:])
	}
}

func TestSync_RefusesADirectoryThatIsNotACloneOfTheRepo(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		wantDetail string
	}{
		{name: "a clone of another repo", origin: "https://example.test/other.git", wantDetail: "it is a clone of https://example.test/other.git"},
		{name: "a clone whose address holds a password", origin: "https://dev:hunter2@example.test/other.git", wantDetail: "it is a clone of https://example.test/other.git"},
		{name: "a clone whose address holds a token", origin: "https://ghp_abc123@example.test/other.git", wantDetail: "it is a clone of https://example.test/other.git"},
		{name: "a clone whose address no URL parser accepts", origin: "https://dev:hunter2^@example.test/other.git", wantDetail: "it is a clone of https://example.test/other.git"},
		{name: "a clone over ftp whose address holds a password", origin: "ftp://dev:hunter2@example.test/other.git", wantDetail: "it is a clone of ftp://example.test/other.git"},
		{name: "a clone whose password holds a slash", origin: "https://dev:hunter2/x@example.test/other.git", wantDetail: "it is a clone of https://example.test/other.git"},
		{name: "a clone over ssh whose address holds a password", origin: "ssh://dev:hunter2@example.test/other.git", wantDetail: "it is a clone of ssh://example.test/other.git"},
		{name: "a clone with a password and no scheme", origin: "dev:hunter2@example.test/other.git", wantDetail: "it is a clone of example.test/other.git"},
		{name: "a clone at a path on this Mac", origin: "/srv/git/b@d.git", wantDetail: "it is a clone of /srv/git/b@d.git"},
		{name: "a clone over an ssh URL", origin: "ssh://git@example.test/team/other.git", wantDetail: "it is a clone of ssh://git@example.test/team/other.git"},
		{name: "a clone over ssh", origin: "git@example.test:team/other.git", wantDetail: "it is a clone of git@example.test:team/other.git"},
		{name: "a directory that is no clone", origin: "", wantDetail: "it is not a git clone with an origin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			git := &fakeGit{origin: tt.origin, occupied: true, head: "aaa111", remote: "bbb222"}

			got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			want := SyncResult{Repo: repo, Dir: dir, Diagnostics: []ng.Diagnostic{{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonUnusable,
				Summary:  dir + " is not a clone of " + repo,
				Detail:   tt.wantDetail,
			}}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("result = %+v, want %+v", got, want)
			}
			if len(git.calls) != 0 {
				t.Errorf("git was asked to %q, want nothing changed", git.calls)
			}
		})
	}
}

func TestSync_LocalWorkInTheWayNamesTheDirectoryAndTheFix(t *testing.T) {
	tests := []struct {
		name    string
		dir     string
		wantFix string
	}{
		{name: "a plain directory", dir: dir, wantFix: "git -C " + dir + " pull --rebase --autostash"},
		{name: "a directory with a space is quoted", dir: "/home/dev/My Files/brain", wantFix: "git -C '/home/dev/My Files/brain' pull --rebase --autostash"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			git := &fakeGit{origin: repo, occupied: true, head: "aaa111", remote: "bbb222", refusal: "fatal: Not possible to fast-forward, aborting."}

			got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: tt.dir})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			want := SyncResult{Repo: repo, Dir: tt.dir, Before: "aaa111", After: "aaa111", Diagnostics: []ng.Diagnostic{{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonUnusable,
				Summary:  tt.dir + " has local changes and cannot be fast-forwarded",
				Detail:   "fatal: Not possible to fast-forward, aborting.",
				Fix:      tt.wantFix,
			}}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("result = %+v, want %+v", got, want)
			}
		})
	}
}

func TestSync_ReturnsAFailureItCannotExplain(t *testing.T) {
	failure := errors.New("git: could not resolve host")
	tests := []struct {
		name     string
		occupied bool
		failing  string
	}{
		{name: "looking at the directory fails", failing: "origin"},
		{name: "the clone fails", failing: "clone"},
		{name: "reading the commit after a clone fails", failing: "head"},
		{name: "reading the commit of a clone that is there fails", occupied: true, failing: "head"},
		{name: "the fetch fails", occupied: true, failing: "fetch"},
		{name: "the fast-forward fails for a reason that is not local work", occupied: true, failing: "fast-forward"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			git := &fakeGit{occupied: tt.occupied, failing: tt.failing, failure: failure}
			if tt.occupied {
				git.origin = repo
			}

			got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

			if !errors.Is(err, failure) {
				t.Errorf("error = %v, want it to wrap %v", err, failure)
			}
			if len(got.Diagnostics) != 0 {
				t.Errorf("diagnostics = %+v, want none for a failure with no known fix", got.Diagnostics)
			}
		})
	}
}

func TestSync_WithNoRepoOrDirectoryAsksGitForNothing(t *testing.T) {
	git := &fakeGit{}

	_, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo})

	if err == nil {
		t.Error("Run returned no error")
	}
	if len(git.calls) != 0 {
		t.Errorf("git was asked to %q, want nothing", git.calls)
	}
}
