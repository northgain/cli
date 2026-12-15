package brain

import (
	"context"
	"slices"
	"testing"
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
	calls    []string
}

func (f *fakeGit) Origin(context.Context, string) (string, bool, error) {
	return f.origin, f.occupied, nil
}

func (f *fakeGit) Clone(_ context.Context, repo, _ string) error {
	f.calls = append(f.calls, "clone")
	f.origin, f.occupied, f.head = repo, true, f.remote
	return nil
}

func (f *fakeGit) Fetch(context.Context, string) error {
	f.calls = append(f.calls, "fetch")
	return nil
}

func (f *fakeGit) FastForward(context.Context, string) error {
	f.calls = append(f.calls, "fast-forward")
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

func equal(a, b SyncResult) bool {
	return a.Repo == b.Repo && a.Dir == b.Dir && a.Cloned == b.Cloned && a.Before == b.Before && a.After == b.After &&
		slices.Equal(a.Diagnostics, b.Diagnostics)
}
