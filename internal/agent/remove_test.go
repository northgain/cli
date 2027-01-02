package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (w *world) remove() Remove {
	return Remove{Locks: w.locks, Reading: w.reading(), Hubs: w.start().Hubs, Requests: w.docker, UserStops: w.stops}
}

// asker gives the one answer yes to every question, and keeps each question.
type asker struct {
	yes   bool
	asked []RemoveQuestion
}

func (a *asker) ConfirmRemoveAgent(_ context.Context, question RemoveQuestion) (bool, error) {
	a.asked = append(a.asked, question)
	return a.yes, nil
}

func TestRemove_YesRemovesAndASecondRunPlansNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	first, firstErr := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})
	second, secondErr := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if firstErr != nil || !reflect.DeepEqual(first.Agent, agenttest.Scratch()) || !first.Found || !slices.Equal(first.Actions, []ng.EndAction{ng.RemoveContainer, ng.RevokeHubToken}) {
		t.Errorf("first Run() = %+v, %v, want worker scratch found, removed and its token revoked", first, firstErr)
	}
	if secondErr != nil || second.Found || len(second.Actions) != 0 {
		t.Errorf("second Run() = %+v, %v, want nothing found and nothing planned", second, secondErr)
	}
	if want := []string{"remove ng-scratch", "leave-hub scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
	if w.locks.Released != 2 {
		t.Errorf("the lock was released %d times, want 2", w.locks.Released)
	}
}

func TestRemove_AsksWhetherTheAgentRunsThenRemovesOnYes(t *testing.T) {
	tests := []struct {
		name        string
		container   ng.ContainerState
		wantRunning bool
	}{
		{name: "a running agent", container: ng.ContainerRunning, wantRunning: true},
		{name: "a stopped agent", container: ng.ContainerStopped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker.Container, w.docker.Labels = tt.container, agenttest.Scratch().Labels()
			ask := &asker{yes: true}

			result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Ask: ask})

			want := []RemoveQuestion{{Agent: agenttest.Scratch(), Running: tt.wantRunning}}
			if !reflect.DeepEqual(ask.asked, want) {
				t.Errorf("asked %+v, want %+v", ask.asked, want)
			}
			if err != nil || w.docker.Container != ng.ContainerMissing || len(result.Actions) != 2 {
				t.Errorf("Run() = %+v, %v with the container %q, want it removed and its token revoked", result, err, w.docker.Container)
			}
		})
	}
}

func TestRemove_DeclinedRemovesNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Ask: &asker{}})

	if err != nil || !result.Declined || len(result.Actions) != 0 || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %v, want it declined and nothing removed", result, err, w.docker.Calls)
	}
}

func TestRemove_NoOneToAskAndNoYesRemovesNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	_, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch"})

	if !errors.Is(err, ng.ErrNoOneToAsk) || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %v with calls %v, want ErrNoOneToAsk and nothing removed", err, w.docker.Calls)
	}
}

func TestRemove_RemovesEveryReaderLeftOfTheAgentEvenOnceItIsGone(t *testing.T) {
	for _, docker := range []*agenttest.Docker{ready(), {}} {
		w := newWorld()
		w.docker = docker
		w.docker.ReadersThere = []ng.Reader{{Name: "ng-scratch_read-0a1b2c3d", Created: readNow()}}

		got, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

		if err != nil || len(got.Diagnostics) != 0 || len(w.docker.ReadersThere) != 0 {
			t.Errorf("Run(found %t) = %+v, %v, readers left %+v, want every reader removed", got.Found, got, err, w.docker.ReadersThere)
		}
	}
}

// lostWorld holds scratch, lead's worker in state, which clones api, holding work, and web, which is clean.
func lostWorld(state ng.ContainerState) (*world, []ng.Clone) {
	w := workerWorld()
	agent := agenttest.Joined(twoRepos())
	w.docker.Container, w.docker.Labels = state, agent.Labels()
	w.docker.Env = map[string]string{ng.GitTokenEnv: "ghp_s3cret"}
	clones := agent.Clones()
	w.docker.Printed = map[string]string{clones[0].Dir: lostArchive("?? notes.md\x00"), clones[1].Dir: agenttest.LostArchive(nil)}
	return w, clones
}

func lostArchive(files string) string {
	return agenttest.LostArchive(map[string]string{"files": files, "commits": "def5678 push with ghp_s3cret\x00"})
}

// requestRemoval removes scratch for lead, discarding the lost work with that ID.
func requestRemoval(t *testing.T, w *world, discard string) RemoveResult {
	t.Helper()
	request := agenttest.Asked(ng.RequestRemove)
	request.Details = ng.RemoveDetails{Discard: discard}.Encode()
	result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", For: &request})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	return result
}

func TestRemove_TheQuestionListsTheUnpushedCommits(t *testing.T) {
	for _, state := range []ng.ContainerState{ng.ContainerRunning, ng.ContainerStopped} {
		t.Run(string(state), func(t *testing.T) {
			w, clones := lostWorld(state)
			ask := &asker{}

			if _, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Ask: ask}); err != nil {
				t.Fatal(err)
			}

			repos := ask.asked[0].Lost.Repos
			if len(repos) != 1 || repos[0].Repo != clones[0].Repo.Name || !slices.Equal(repos[0].Commits.Names, []string{"def5678 push with [redacted]"}) || !slices.Equal(repos[0].Files.Names, []string{"?? notes.md"}) {
				t.Errorf("asked with %+v, want api's commit, its token redacted, and its file", repos)
			}
			if slices.Contains(w.docker.Calls, "boot ng-scratch") || w.docker.Container != state || len(w.docker.ReadersThere) != 0 {
				t.Errorf("after %q it is %q with readers %+v, want it as it was", w.docker.Calls, w.docker.Container, w.docker.ReadersThere)
			}
		})
	}
}

func TestRemove_ForARequestRemovesAtOnceWhatLosesNothing(t *testing.T) {
	w, clones := lostWorld(ng.ContainerStopped)
	w.docker.Printed[clones[0].Dir] = agenttest.LostArchive(nil)

	first, second := requestRemoval(t, w, ""), requestRemoval(t, w, "")

	if first.Failed() || !slices.Equal(first.Actions, []ng.EndAction{ng.RemoveContainer, ng.RevokeHubToken}) || len(first.Lost.Repos) != 0 {
		t.Errorf("Run() = %+v, want it removed with nothing lost", first)
	}
	if second.Failed() || second.Found || len(second.Actions) != 0 {
		t.Errorf("the same request again = %+v, want nothing left to do", second)
	}
}

func TestRemove_ForARequestDiscardsOnlyWhatItWasToldOf(t *testing.T) {
	w, clones := lostWorld(ng.ContainerRunning)

	told := requestRemoval(t, w, "")
	untouched := changes(slices.DeleteFunc(slices.Clone(w.docker.Calls), func(call string) bool { return strings.HasPrefix(call, "read ") }))
	w.docker.Printed[clones[0].Dir] = lostArchive("?? notes.md\x00?? more.md\x00")
	changed := requestRemoval(t, w, told.Lost.ID)
	stands := w.docker.Container
	removed := requestRemoval(t, w, changed.Lost.ID)

	if !told.Failed() || len(told.Lost.Repos) != 1 || len(untouched) != 0 {
		t.Errorf("the first request = %+v after %q, want it told of api and nothing changed", told, untouched)
	}
	if !changed.Failed() || stands != ng.ContainerRunning || len(changed.Lost.Repos[0].Files.Names) != 2 {
		t.Errorf("a discard of what it was told before = %+v leaving it %q, want it told of both files", changed, stands)
	}
	if removed.Failed() || w.docker.Container != ng.ContainerMissing || len(removed.Lost.Repos) != 1 {
		t.Errorf("a discard of both = %+v leaving it %q, want it removed, saying what was lost", removed, w.docker.Container)
	}
}

func TestRemove_ForARequestSaysWhatItCannotCheckAndStillDiscardsIt(t *testing.T) {
	tests := []struct {
		name  string
		state ng.ContainerState
		spoil func(*agenttest.Docker)
		// web means web can still be checked.
		web bool
	}{
		{name: "a paused worker", state: "paused", spoil: func(*agenttest.Docker) {}},
		{name: "an image that lacks git", state: ng.ContainerRunning, spoil: func(d *agenttest.Docker) { d.ReadErr = ng.ErrLacksProgram }},
		{name: "a copy that fails", state: ng.ContainerStopped, spoil: func(d *agenttest.Docker) { d.CopyErr = errors.New("copy failed") }},
		{name: "a history too large to copy", state: ng.ContainerStopped, spoil: func(d *agenttest.Docker) { d.CutAt = ".git/objects/pack/big.pack" }},
		{name: "files too large to copy", state: ng.ContainerStopped, spoil: func(d *agenttest.Docker) { d.CutAt = "src/big.bin" }},
		{name: "one repo whose read prints no archive", state: ng.ContainerRunning, web: true, spoil: func(d *agenttest.Docker) { d.Printed[twoRepos().Clones()[0].Dir] = "nonsense" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, _ := lostWorld(tt.state)
			tt.spoil(w.docker)

			told := requestRemoval(t, w, "")
			stands := w.docker.Container
			removed := requestRemoval(t, w, told.Lost.ID)

			wantRepos := 2
			if tt.web {
				wantRepos = 1
			}
			if stopped, _ := ng.StoppedBy(told.Diagnostics); stopped.Reason != ng.ReasonCheckFailed || len(told.Lost.Repos) != wantRepos || stands != tt.state {
				t.Errorf("the first request = %+v leaving it %q, want %d repos ng could not check and nothing changed", told, stands, wantRepos)
			}
			if removed.Failed() || w.docker.Container != ng.ContainerMissing {
				t.Errorf("a discard = %+v leaving it %q, want it removed", removed, w.docker.Container)
			}
		})
	}
}

func TestRemove_ForARequestIsNoWayAroundTheUsersStop(t *testing.T) {
	w := workerWorld()
	if _, err := w.stop().Run(t.Context(), StopInput{Target: "scratch"}); err != nil {
		t.Fatal(err)
	}

	removed := requestRemoval(t, w, "")
	w.docker.Standing = ng.RequestStanding{Stands: true}
	refused, refusedErr := carryOut(t, w, ng.RequestStart)
	byUser, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch"})
	started, startErr := carryOut(t, w, ng.RequestStart)

	if removed.Failed() || len(removed.Actions) == 0 {
		t.Errorf("the removal = %+v, want it done", removed)
	}
	if refusedErr != nil || whyRefused(refused) != ng.ReasonStoppedByUser {
		t.Errorf("a start after it = %+v, %v, want it refused until the user agrees", refused, refusedErr)
	}
	if err != nil || byUser.Found || !slices.Equal(byUser.Actions, []ng.EndAction{ng.ForgetUserStop}) {
		t.Errorf("the user's own removal = %+v, %v, want only the record gone, and no question", byUser, err)
	}
	if startErr != nil || started.Failed() {
		t.Errorf("a start after that = %+v, %v, want it done", started, startErr)
	}
}

func TestRemove_CancelledWhileItChecksRemovesNothing(t *testing.T) {
	w, _ := lostWorld(ng.ContainerRunning)
	ctx, cancel := context.WithCancel(t.Context())
	w.docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "read ") {
			cancel()
		}
	}

	_, err := w.remove().Run(ctx, RemoveInput{Target: "scratch", Ask: &asker{yes: true}})

	if !errors.Is(err, context.Canceled) || w.docker.Container != ng.ContainerRunning {
		t.Errorf("Run() = %v leaving it %q, want it cancelled and the agent there", err, w.docker.Container)
	}
}
