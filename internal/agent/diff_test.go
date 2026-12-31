package agent

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func (w *world) diff() Diff {
	return Diff{Reading: w.reading()}
}

// twoRepos is the scratch agent cloning two repos.
func twoRepos() ng.Agent {
	agent := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake"}
	agent.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api"), ngtest.Repo("https://github.com/northgain/web")}
	return agent
}

func diffWorld(state ng.ContainerState) (*world, []ng.Clone) {
	agent := twoRepos()
	w := readingWorld(state, "")
	w.docker.Labels = agent.Labels()
	clones := agent.Clones()
	w.docker.Printed = map[string]string{
		clones[0].Dir: agenttest.DiffArchive(map[string]string{
			"default": "main", "commits": "commit abc\n    push with ghp_s3cret\n", "uncommitted": "+changed\n", "untracked": "new.txt\x00notes/ghp_s3cret.md\x00",
		}),
		clones[1].Dir: agenttest.DiffArchive(map[string]string{"default": "trunk"}),
	}
	return w, clones
}

func TestDiff_ReadsEachRepoOfARunningAgentInItsOwnReadWithTokensRedacted(t *testing.T) {
	w, clones := diffWorld(ng.ContainerRunning)

	got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Repos) != 2 || got.Repos[0].Default != "main" || got.Repos[1].Default != "trunk" {
		t.Fatalf("Repos = %+v, want api on main then web on trunk", got.Repos)
	}
	api := got.Repos[0]
	if api.Commits.Text != "commit abc\n    push with [redacted]\n" || api.Uncommitted.Text != "+changed\n" ||
		!slices.Equal(api.Untracked.Names, []string{"new.txt", "notes/[redacted].md"}) {
		t.Errorf("api = %+v, want its commit redacted, its change, and both untracked files with the token redacted", api)
	}
	want := []string{"read ng-scratch " + clones[0].Dir, "read ng-scratch " + clones[1].Dir}
	if !slices.Equal(w.docker.Calls, want) || len(got.Diagnostics) != 0 {
		t.Errorf("calls = %q, diagnostics = %+v, want %q and none", w.docker.Calls, got.Diagnostics, want)
	}
}

func TestDiff_GivesEachRepoAnEvenShareOfTheSizeLimit(t *testing.T) {
	w, _ := diffWorld(ng.ContainerRunning)

	if _, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	share := strconv.Itoa(mostPrinted / 2 / diffParts)
	for _, read := range w.docker.Reads {
		if read.Command[4] != share {
			t.Errorf("the read of %s cuts each part at %s bytes, want %s", read.Dir, read.Command[4], share)
		}
	}
}

func TestDiff_StillShowsTheOtherReposWhenOneCannotBeRead(t *testing.T) {
	w, clones := diffWorld(ng.ContainerRunning)
	w.docker.Printed[clones[0].Dir] = "not an archive"

	got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Repos) != 1 || got.Repos[0].Default != "trunk" {
		t.Errorf("Repos = %+v, want web alone", got.Repos)
	}
	if len(got.Diagnostics) != 1 || got.Diagnostics[0].Summary != "ng could not read the changes in "+clones[0].Repo.Name {
		t.Errorf("Diagnostics = %+v, want one naming api", got.Diagnostics)
	}
}

func TestDiff_ReadsAStoppedAgentsReposLookingUpItsImageAndOldReadersOnce(t *testing.T) {
	w, clones := diffWorld(ng.ContainerStopped)

	got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	calls := withoutSuffix(w.docker.Calls)
	count := func(call string) int {
		return len(slices.DeleteFunc(slices.Clone(calls), func(c string) bool { return c != call }))
	}
	if count("image-of ng-scratch") != 1 || w.docker.ReaderLists != 1 {
		t.Errorf("calls = %q, want the image and the old readers looked up once for both repos", calls)
	}
	for _, clone := range clones {
		if copied := "copy-in " + strings.TrimPrefix(clone.Dir, ng.AgentHome+"/"); !slices.Contains(calls, copied) {
			t.Errorf("calls = %q, want %q: the whole clone copied in", calls, copied)
		}
	}
	if len(got.Repos) != 2 || len(w.docker.ReadersThere) != 0 {
		t.Errorf("Repos = %d, readers left = %+v, want both read and none left", len(got.Repos), w.docker.ReadersThere)
	}
}

func TestDiff_SaysWhatACopyCutAtTheLimitLeftOut(t *testing.T) {
	tests := []struct {
		name        string
		cutAt       string
		gitFails    bool
		wantRepos   int
		wantSummary string
	}{
		{
			name: "files past the limit show only the commits", cutAt: "src/big.bin", wantRepos: 2,
			wantSummary: "are too large to read while worker scratch is stopped, so only its commits are shown",
		},
		{name: "history past the limit shows nothing of the repo", cutAt: ".git/objects/pack/big.pack", wantSummary: "is too large to read while it is stopped"},
		{
			name: "files past the limit before the history was copied show nothing of the repo", cutAt: ".cache/big.bin", gitFails: true,
			wantSummary: "is too large to read while worker scratch is stopped",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, clones := diffWorld(ng.ContainerStopped)
			w.docker.CutAt = tt.cutAt
			if tt.gitFails {
				for _, clone := range clones {
					w.docker.Printed[clone.Dir] = agenttest.DiffArchive(map[string]string{"default": "", "commits.failed": "fatal: not a git repository"})
				}
			}

			got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(got.Repos) != tt.wantRepos {
				t.Errorf("Repos = %d, want %d", len(got.Repos), tt.wantRepos)
			}
			for _, repo := range got.Repos {
				if repo.Uncommitted.Text != "" || len(repo.Untracked.Names) != 0 {
					t.Errorf("repo %s = %+v, want nothing uncommitted shown from a cut copy", repo.Repo.Name, repo)
				}
			}
			if !slices.ContainsFunc(got.Diagnostics, func(d ng.Diagnostic) bool { return strings.Contains(d.Summary, tt.wantSummary) }) {
				t.Errorf("Diagnostics = %+v, want one saying %q", got.Diagnostics, tt.wantSummary)
			}
		})
	}
}

func TestDiff_SaysWhatItCannotRead(t *testing.T) {
	tests := []struct {
		name        string
		agent       ng.Agent
		readErr     error
		wantSummary string
	}{
		{name: "an agent that clones no repo", agent: ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake"}, wantSummary: "worker scratch clones no repo, so it has no changes to show"},
		{name: "an image without git", agent: twoRepos(), readErr: ng.ErrLacksProgram, wantSummary: "ng cannot read the repos of worker scratch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := readingWorld(ng.ContainerRunning, "")
			w.docker.Labels = tt.agent.Labels()
			w.docker.ReadErr = tt.readErr

			got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !slices.ContainsFunc(got.Diagnostics, func(d ng.Diagnostic) bool { return d.Summary == tt.wantSummary }) {
				t.Errorf("Diagnostics = %+v, want %q", got.Diagnostics, tt.wantSummary)
			}
		})
	}
}

func TestDiff_CancelledBetweenReposIsCancelledAndReadsNoMore(t *testing.T) {
	w, _ := diffWorld(ng.ContainerRunning)
	ctx, cancel := context.WithCancel(t.Context())
	w.docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "read ") {
			cancel()
		}
	}

	_, err := w.diff().Run(ctx, DiffInput{Target: "scratch"})

	if !errors.Is(err, context.Canceled) || len(w.docker.Reads) != 1 {
		t.Errorf("Run = %v after %d reads, want it cancelled after the first", err, len(w.docker.Reads))
	}
}
