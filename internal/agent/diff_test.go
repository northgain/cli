package agent

import (
	"archive/tar"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func (w *world) diff() Diff {
	return Diff{
		Kinds: w.kinds, Containers: w.docker, Readers: w.docker, ReaderList: w.docker, Secrets: w.docker,
		Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
	}
}

// twoRepos is the scratch agent cloning two repos.
func twoRepos() ng.Agent {
	agent := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake"}
	agent.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api"), ngtest.Repo("https://github.com/northgain/web")}
	return agent
}

// diffArchive is what the diff read prints for one repo whose files are named as the read names them.
func diffArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./0/" + name, Size: int64(len(files[name])), Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.String()
}

func diffWorld(t *testing.T, state ng.ContainerState) (*world, []ng.Clone) {
	t.Helper()
	agent := twoRepos()
	w := readingWorld(state, "")
	w.docker.Labels = agent.Labels()
	clones := agent.Clones()
	w.docker.Printed = map[string]string{
		clones[0].Dir: diffArchive(t, map[string]string{"default": "main", "commits": "commit abc\n    push with ghp_s3cret\n", "uncommitted": "+changed\n", "untracked": "new.txt\x00notes/ghp_s3cret.md\x00"}),
		clones[1].Dir: diffArchive(t, map[string]string{"default": "trunk"}),
	}
	return w, clones
}

func TestDiff_ReadsEachRepoOfARunningAgentInItsOwnReadWithTokensRedacted(t *testing.T) {
	w, clones := diffWorld(t, ng.ContainerRunning)

	got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Repos) != 2 || got.Repos[0].Default != "main" || got.Repos[1].Default != "trunk" {
		t.Fatalf("Repos = %+v, want api on main then web on trunk", got.Repos)
	}
	api := got.Repos[0]
	if api.Commits.Text != "commit abc\n    push with [redacted]\n" || api.Uncommitted.Text != "+changed\n" || !slices.Equal(api.UntrackedNames(), []string{"new.txt", "notes/[redacted].md"}) {
		t.Errorf("api = %+v, want its commit redacted, its change, and both untracked files with the token redacted", api)
	}
	want := []string{"read ng-scratch " + clones[0].Dir, "read ng-scratch " + clones[1].Dir}
	if !slices.Equal(w.docker.Calls, want) || len(got.Diagnostics) != 0 {
		t.Errorf("calls = %q, diagnostics = %+v, want %q and none", w.docker.Calls, got.Diagnostics, want)
	}
}

func TestDiff_SplitsTheSizeLimitEvenlyAcrossReposAndParts(t *testing.T) {
	clones := twoRepos().Clones()

	got := ng.DiffRead(clones[:1], mostPrinted/len(clones)/diffParts)

	if want := strconv.Itoa(mostPrinted / 6); got[4] != want {
		t.Errorf("the read cuts each part at %s bytes, want %s", got[4], want)
	}
}

func TestDiff_StillShowsTheOtherReposWhenOneCannotBeRead(t *testing.T) {
	w, clones := diffWorld(t, ng.ContainerRunning)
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

func TestDiff_ReadsAStoppedAgentsReposInReadersItRemoves(t *testing.T) {
	w, clones := diffWorld(t, ng.ContainerStopped)

	got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Repos) != 2 || len(w.docker.ReadersThere) != 0 || w.docker.Container != ng.ContainerStopped {
		t.Errorf("Repos = %d, readers left = %+v, container %q, want both read, none left, and the agent stopped", len(got.Repos), w.docker.ReadersThere, w.docker.Container)
	}
	copied := strings.TrimPrefix(clones[0].Dir, ng.AgentHome+"/")
	if !slices.Contains(w.docker.Calls, "copy-in "+copied+" ") {
		t.Errorf("calls = %q, want the whole of %s copied in", w.docker.Calls, copied)
	}
}

func TestDiff_SaysWhatACopyCutAtTheLimitLeftOut(t *testing.T) {
	tests := []struct {
		name        string
		cutAt       string
		wantRepos   int
		wantSummary string
	}{
		{name: "files past the limit show only the commits", cutAt: "src/big.bin", wantRepos: 2, wantSummary: "are too large to read while worker scratch is stopped, so only its commits are shown"},
		{name: "history past the limit shows nothing of the repo", cutAt: ".git/objects/pack/big.pack", wantRepos: 0, wantSummary: "is too large to read while it is stopped"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, _ := diffWorld(t, ng.ContainerStopped)
			w.docker.CutAt = tt.cutAt

			got, err := w.diff().Run(t.Context(), DiffInput{Target: "scratch"})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(got.Repos) != tt.wantRepos {
				t.Errorf("Repos = %d, want %d", len(got.Repos), tt.wantRepos)
			}
			for _, repo := range got.Repos {
				if repo.Uncommitted.Text != "" || repo.Untracked.Text != "" {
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

func TestDiff_ACancelledReadIsAnError(t *testing.T) {
	w, _ := diffWorld(t, ng.ContainerRunning)
	w.docker.ReadErr = errors.New("cancelled")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := w.diff().Run(ctx, DiffInput{Target: "scratch"}); err == nil {
		t.Error("Run of a cancelled read succeeded")
	}
}
