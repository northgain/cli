package runner

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func readable() *agenttest.Docker {
	workers := agenttest.LeadsWorker()
	workers.Printed = map[string]string{"/home/agent/scratch": "0\nagent: I fixed it.\n"}
	workers.Shown = "ready\n"
	return workers
}

func (h *hub) answered() []ng.RequestAnswer {
	synctest.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ng.RequestAnswer(nil), h.answers...)
}

func TestRunner_AnswersEachReadWithWhatItFound(t *testing.T) {
	for action, found := range map[ng.RequestAction]func(ng.RequestAnswer) bool{
		ng.RequestWorkers: func(a ng.RequestAnswer) bool {
			return a.Team != nil && len(a.Team.Workers) == 1 && a.Team.Workers[0].Worker == "scratch"
		},
		ng.RequestLogs: func(a ng.RequestAnswer) bool {
			return a.Log != nil && len(a.Log.Entries) == 1 && a.Log.Entries[0].Words.Text == "I fixed it." && len(a.Log.Screen) == 1
		},
		// The worker clones no repo.
		ng.RequestDiff: func(a ng.RequestAnswer) bool {
			return a.Changes != nil && len(a.Changes.Repos) == 0 && len(a.Problems) == 1
		},
	} {
		t.Run(string(action), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHub()
				h.workers = []ng.HubWorker{{HubAgent: agenttest.Joined(agenttest.Scratch()).HubAgent(), Orchestrator: agenttest.Lead}}
				stop := carrying(t, h, readable())

				h.ask(action)

				if got := h.answered(); len(got) != 1 || !found(got[0]) || ng.Stopped(got[0].Problems) {
					t.Errorf("the hub was answered %+v, want what was read", got)
				}
				stop()
				if said := h.log.String(); strings.Contains(said, "carried out") {
					t.Errorf("ng run logged %q, want no line for a read", said)
				}
			})
		})
	}
}

func TestRunner_WorkersAreNotReadUntilAHubThatCameBackSaysWhoseTheyAre(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers, docker := newHub(), readable(), &agenttest.ChangingDocker{}
		h.workers = []ng.HubWorker{{HubAgent: agenttest.Joined(agenttest.Scratch()).HubAgent(), Orchestrator: agenttest.Lead}}
		begun := 0
		workers.OnCall = func(string) {
			if begun++; begun == 1 {
				workers.BeginErr = errors.New("the hub is going down")
			} else {
				workers.BeginErr = nil
			}
		}
		carryingOver(t, h, workers, docker)
		h.ask(ng.RequestWorkers)
		synctest.Wait()
		unchanged := func(*agenttest.Docker) {}
		show(docker, ng.AgentWaiting, ng.HealthUnhealthy)
		docker.Change("", 1, unchanged)
		wait(t, 2*time.Second)
		h.mu.Lock()
		h.watchErr = errors.New("docker is busy")
		h.mu.Unlock()
		show(docker, ng.AgentWaiting, ng.HealthHealthy)
		docker.Change("", 1, unchanged)
		wait(t, 20*time.Second)
		unheard := h.answered()

		h.mu.Lock()
		h.watchErr = nil
		h.mu.Unlock()
		wait(t, 20*time.Second)

		if got := h.answered(); len(unheard) != 0 || len(got) != 1 || got[0].Team == nil || len(got[0].Team.Workers) != 1 {
			t.Errorf("the hub was answered %+v before it said whose the workers are, and %+v after, want only the worker, after", unheard, got)
		}
	})
}

func TestRunner_AnOlderPageOfAStoppedWorkersLogSaysNothingOfItsScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), readable()
		workers.Container = ng.ContainerStopped
		workers.Printed = map[string]string{"/home/agent/scratch": "0\nagent: first\nagent: second\n"}
		carrying(t, h, workers)
		h.ask(ng.RequestLogs)
		newest := h.answered()[0]
		older := agenttest.Asked(ng.RequestLogs)
		older.Key, older.Details = strings.Repeat("f", 32), ng.LogDetails{Before: newest.Log.Entries[0].ID}.Encode()

		h.mu.Lock()
		h.requests = append(h.requests, older)
		h.tell()
		h.mu.Unlock()

		got := h.answered()
		if len(newest.Problems) != 1 || len(got) != 2 || len(got[1].Problems) != 0 || len(got[1].Log.Entries) != 1 || got[1].Log.Entries[0].Words.Text != "first" {
			t.Errorf("the hub was answered %+v, want the screen missed on the newest page alone, and the older entry after it", got)
		}
	})
}

func TestRunner_AReadDoesNotWaitForALongStartOfTheSameWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), readable()
		workers.BootHangs = true
		carrying(t, h, workers)
		h.ask(ng.RequestRestart)
		before := len(h.answered())

		h.ask(ng.RequestLogs)

		if got := h.answered(); before != 0 || len(got) != 1 || got[0].Log == nil {
			t.Errorf("the hub was answered %+v after %d, want the log while the restart still runs", got, before)
		}
	})
}

func TestRunner_WhatDockerSaidOfAReadIsLoggedOnTheMacAndNotToldToTheOrchestrator(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), readable()
		workers.ScreenErr = errors.New("open /Users/dev/.docker/run: permission denied")
		stop := carrying(t, h, workers)

		h.ask(ng.RequestLogs)
		synctest.Wait()
		h.ask(ng.RequestLogs)

		got := h.answered()
		if len(got) != 2 || got[0].Log == nil || len(got[0].Problems) != 1 || strings.Contains(got[0].Encode(), "/Users/dev") {
			t.Errorf("the hub was answered %+v, want the log and a warning with nothing of the Mac in it", got)
		}
		stop()
		if said := strings.Count(h.log.String(), "/Users/dev/.docker/run"); said != 1 {
			t.Errorf("ng run logged why %d times for 2 reads, want once: %s", said, h.log.String())
		}
	})
}

func TestRunner_ARepoThatCannotBeReadHidesNoOtherOfADiff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), readable()
		worker := agenttest.Joined(agenttest.Scratch())
		worker.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api"), ngtest.Repo("https://github.com/northgain/cli")}
		workers.Labels, workers.Container = worker.Labels(), ng.ContainerStopped
		workers.Printed = map[string]string{worker.Clones()[1].Dir: agenttest.DiffArchive(map[string]string{"default": "main", "commits": "+tea"})}
		workers.OnCall = func(call string) {
			workers.CutAt = ""
			if strings.HasPrefix(call, "copy-in scratch/api") {
				workers.CutAt = ".git/objects/pack/big.pack"
			}
		}
		carrying(t, h, workers)

		h.ask(ng.RequestDiff)

		got := h.answered()
		if len(got) != 1 || !ng.Stopped(got[0].Problems) || got[0].Changes == nil || len(got[0].Changes.Repos) != 1 || got[0].Changes.Repos[0].Commits.Text != "+tea" {
			t.Errorf("the hub was answered %+v, want the changes of the repo that could be read, and why the other could not", got)
		}
	})
}

func TestRunner_AnswersAnOrchestratorOnATicketWithItsChildren(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		workers.Container, workers.Labels = ng.ContainerRunning, agenttest.LeadOn("api-42").Labels()
		carrying(t, h, workers)

		h.ask(ng.RequestChildren)

		if got := h.answered(); len(got) != 1 || len(got[0].Problems) != 0 || got[0].Children == nil || got[0].Children.Ticket != "api-42" {
			t.Errorf("the hub was answered %+v, want the children of api-42", got)
		}
	})
}
