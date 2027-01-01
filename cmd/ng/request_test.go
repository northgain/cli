//go:build docker

package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// TestRun_AnOrchestratorStartsAWorkerThatRunsItsFirstInstructionAndStopsIt runs each pinned harness, so an upgrade that no longer takes
// an opening message, or that gives up on a tool that takes as long as a start, fails here.
func TestRun_AnOrchestratorStartsAWorkerThatRunsItsFirstInstructionAndStopsIt(t *testing.T) {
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
			waitUntilWorking(t, worker)
			worker.letAnswer(t)
			worker.letAnswer(t)
			worker.waitFor(t, ng.Activity{State: ng.AgentDone})
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})
			lead.say(t, "please stop "+worker.name)
			lead.waitFor(t, ng.Activity{State: ng.AgentWorking})
			lead.letAnswer(t)
			lead.letAnswer(t)
			lead.waitFor(t, ng.Activity{State: ng.AgentDone})

			if found, err := lead.engine.FindAgent(t.Context(), worker.name); err != nil || found.State != ng.ContainerStopped {
				t.Errorf("the worker is %q, %v; want it kept and stopped", found.State, err)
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
				{lead.name, "ng_request_stop", "Stopped worker " + worker.name},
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

// waitUntilWorking waits longer than waitFor for an agent whose container is still being made.
func waitUntilWorking(t *testing.T, a talkingAgent) {
	t.Helper()
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	late := time.After(90 * time.Second)
	for listedAgent(t, a.engine, a.name).State != ng.AgentWorking {
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("ng ls says %+v of %s, want it working on its first instruction", listedAgent(t, a.engine, a.name), a.name)
		}
	}
}
