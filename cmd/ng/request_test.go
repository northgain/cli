//go:build docker

package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// TestRun_AnOrchestratorStartsAWorkerThatRunsItsFirstInstructionReadsItAndStopsIt runs each pinned harness, so an upgrade that no longer takes
// an opening message, or that gives up on a tool that takes as long as a start, fails here.
func TestRun_AnOrchestratorStartsAWorkerThatRunsItsFirstInstructionReadsItAndStopsIt(t *testing.T) {
	model := fakeModel(t)
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			lead, home, start := newWorkerOnFakeModel(t, harness, model)
			worker := talkingAgent{engine: lead.engine, name: lead.name + "-worker"}
			container := ng.Agent{Target: worker.name}.Container()
			t.Cleanup(func() {
				if result, err := (command.Runner{}).Run(context.Background(), "docker", "container", "rm", "--force", container); err != nil {
					t.Errorf("remove %s: %v", container, result.Explain(err))
				}
			})
			var started bytes.Buffer
			app := cli.App{Stdout: &started, Stderr: &started, Start: start}
			if code := app.Run(t.Context(), []string{"start", "orchestrator", lead.name, "--harness", harness.ID()}); code != 0 {
				t.Fatalf("ng start exited %d:\n%s", code, started.String())
			}
			waitUntilAnswering(t, lead.engine, start.Hubs.Hub)
			stop := runningNG(t, lead.engine, home, start)
			lead.waitFor(t, ng.Activity{State: ng.AgentWaiting})

			lead.say(t, "please start "+worker.name+" on "+harness.ID())
			lead.waitFor(t, ng.Activity{State: ng.AgentWorking})
			lead.letAnswer(t)
			worker.waitWithin(t, 90*time.Second, ng.Activity{State: ng.AgentWorking})
			worker.letAnswer(t)
			worker.letAnswer(t)
			worker.waitFor(t, ng.Activity{State: ng.AgentDone})
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})
			lead.say(t, "please read "+worker.name)
			lead.waitFor(t, ng.Activity{State: ng.AgentWorking})
			lead.letAnswer(t)
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})
			if got := listedAgent(t, lead.engine, worker.name).State; got != ng.AgentDone {
				t.Errorf("the worker is %s once it was read, want it done still", got)
			}
			lead.say(t, "please stop "+worker.name)
			lead.waitFor(t, ng.Activity{State: ng.AgentWorking})
			lead.letAnswer(t)
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})

			if found, err := lead.engine.FindAgent(t.Context(), worker.name); err != nil || found.State != ng.ContainerStopped {
				t.Errorf("the worker is %q, %v; want it kept and stopped", found.State, err)
			}
			userStop := agent.Stop{Locks: testDirs(home).Locks, Containers: lead.engine, UserStops: testDirs(home).State, Now: agenttest.StoppedAt}
			if result, err := userStop.Run(t.Context(), agent.StopInput{Target: worker.name}); err != nil || result.Failed() {
				t.Errorf("the user's stop = %+v, %v", result, err)
			}
			lead.say(t, "please start "+worker.name)
			lead.waitFor(t, ng.Activity{State: ng.AgentWorking})
			lead.letAnswer(t)
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})
			if found, err := lead.engine.FindAgent(t.Context(), worker.name); err != nil || found.State != ng.ContainerStopped {
				t.Errorf("the worker the user stopped is %q, %v; want it still stopped", found.State, err)
			}
			stop()
			stopHub(t, start.Hubs)
			calls, err := openCopy(t, start.Hubs.Hub).Calls(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []struct{ caller, tool, output string }{
				{lead.name, "ng_request_start", "Started worker " + worker.name},
				{worker.name, "ng_siblings", lead.name},
				// What the worker was told, and what it answered.
				{lead.name, "ng_logs", "Begin the task your instructions give you"},
				{lead.name, "ng_logs", "All finished."},
				{lead.name, "ng_request_stop", "Stopped worker " + worker.name},
				{lead.name, "ng_request_start", "The user told ng to stop worker " + worker.name},
			} {
				if !slices.ContainsFunc(calls, func(c ng.AuditedCall) bool {
					return c.Caller == want.caller && c.Tool == want.tool && strings.Contains(c.Output, want.output)
				}) {
					t.Errorf("the hub's calls are %+v; want %s by %s answered with %q", calls, want.tool, want.caller, want.output)
				}
			}
		})
	}
}
