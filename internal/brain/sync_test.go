package brain

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

const (
	repo = "https://example.test/northgain/brain.git"
	dir  = "/home/dev/.local/share/ng/brain"
)

// fakeGit is a remote and at most one clone of it.
type fakeGit struct {
	// origin is where the clone at dir came from; occupied with no origin is a directory that is no clone.
	origin   string
	occupied bool
	head     string
	remote   string
	// refusal is why the clone cannot be fast-forwarded.
	refusal error
	failing error
	calls   []string
}

func (f *fakeGit) Origin(context.Context, string) (string, bool, error) {
	return f.origin, f.occupied, nil
}

func (f *fakeGit) Clone(_ context.Context, repo, _ string) error {
	f.calls = append(f.calls, "clone")
	if f.failing != nil {
		return f.failing
	}
	f.origin, f.occupied, f.head = repo, true, f.remote
	return nil
}

func (f *fakeGit) Fetch(context.Context, string) error {
	f.calls = append(f.calls, "fetch")
	return f.failing
}

func (f *fakeGit) FastForward(context.Context, string) error {
	f.calls = append(f.calls, "fast-forward")
	if f.refusal != nil {
		return f.refusal
	}
	f.head = f.remote
	return nil
}

func (f *fakeGit) Head(context.Context, string) (string, error) {
	return f.head, nil
}

func TestSync_ClonesWhenTheDirectoryIsMissing(t *testing.T) {
	git := &fakeGit{remote: "aaa111"}

	got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (SyncResult{Repo: repo, Dir: dir, Cloned: true, After: "aaa111"}); !equal(got, want) {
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
	if want := (SyncResult{Repo: repo, Dir: dir, Before: "aaa111", After: "bbb222"}); !equal(got, want) {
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
	if want := (SyncResult{Repo: repo, Dir: dir, Before: "aaa111", After: "aaa111"}); !equal(got, want) {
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
			if !equal(got, want) {
				t.Errorf("result = %+v, want %+v", got, want)
			}
			if len(git.calls) != 0 {
				t.Errorf("git was asked to %q, want nothing changed", git.calls)
			}
		})
	}
}

func TestSync_ACloneThatCannotFastForwardNamesTheDirectoryAndTheFix(t *testing.T) {
	git := &fakeGit{origin: repo, occupied: true, head: "aaa111", remote: "bbb222", refusal: errors.New("git merge: Not possible to fast-forward")}

	got, err := Sync{Git: git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := SyncResult{Repo: repo, Dir: dir, Before: "aaa111", After: "aaa111", Diagnostics: []ng.Diagnostic{{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  dir + " has local changes and cannot be fast-forwarded",
		Detail:   "git merge: Not possible to fast-forward",
		Fix:      "git -C " + dir + " pull --rebase --autostash",
	}}}
	if !equal(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestSync_ReturnsAFailureItCannotExplain(t *testing.T) {
	tests := []struct {
		name string
		git  *fakeGit
	}{
		{name: "a clone that fails", git: &fakeGit{failing: errors.New("git clone: repository not found")}},
		{name: "a fetch that fails", git: &fakeGit{origin: repo, occupied: true, failing: errors.New("git fetch: could not resolve host")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Sync{Git: tt.git}.Run(t.Context(), SyncInput{Repo: repo, Dir: dir})

			if !errors.Is(err, tt.git.failing) {
				t.Errorf("error = %v, want it to wrap %v", err, tt.git.failing)
			}
		})
	}
}

func TestSync_ACancelledFastForwardIsAnErrorNotADiagnostic(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	git := &fakeGit{origin: repo, occupied: true, refusal: context.Canceled}

	_, err := Sync{Git: git}.Run(ctx, SyncInput{Repo: repo, Dir: dir})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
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

func equal(a, b SyncResult) bool {
	return a.Repo == b.Repo && a.Dir == b.Dir && a.Cloned == b.Cloned && a.Before == b.Before && a.After == b.After &&
		slices.Equal(a.Diagnostics, b.Diagnostics)
}
