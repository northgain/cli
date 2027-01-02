//go:build docker

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
)

func TestStopStartRm_StoppedWorkerResumesItsHarnessThenRmRemovesIt(t *testing.T) {
	engine, home, name, start := startedWorker(t, madeUpLogin)
	locks := lock.New(filepath.Join(home, "locks"))
	app := func(out *bytes.Buffer) cli.App {
		return cli.App{
			Stdout: out, Stderr: out, Start: start,
			Stop:   agent.Stop{Locks: locks, Containers: engine, UserStops: config.NewState(home), Now: agenttest.StoppedAt},
			Remove: agent.Remove{Locks: locks, Reading: agent.Reading{Containers: engine, Cleanup: engine}, UserStops: config.NewState(home)},
		}
	}
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code := app(&out).Run(t.Context(), args); code != 0 {
			t.Fatalf("ng %s exited %d:\n%s", strings.Join(args, " "), code, out.String())
		}
		return out.String()
	}

	listed := func() ng.AgentState { return listedAgent(t, engine, name).State }

	talkingAgent{engine: engine, name: name}.waitFor(t, ng.Activity{State: ng.AgentWaiting})
	stopped := run("stop", name)
	stoppedState := listed()
	stoppedAgain := run("stop", name)
	found, err := engine.FindAgent(t.Context(), name)
	if err != nil || found.State != ng.ContainerStopped {
		t.Fatalf("after ng stop the container is %q, %v; want it kept and stopped", found.State, err)
	}
	resumed := run("start", "worker", name)
	removed := run("rm", name, "--yes")
	removedAgain := run("rm", name, "--yes")
	removedState := listed()

	if stoppedState != ng.AgentStopped || removedState != "" {
		t.Errorf("ng ls said %q once stopped and %q once removed; want stopped and no row", stoppedState, removedState)
	}
	if want := "Stopped worker " + name + "."; !strings.Contains(stopped, want) {
		t.Errorf("ng stop printed %q, want %q", stopped, want)
	}
	if want := "worker " + name + " is already stopped. An orchestrator it belongs to may not start it until you agree.\n"; stoppedAgain != want {
		t.Errorf("a second ng stop printed %q, want %q", stoppedAgain, want)
	}
	if !strings.Contains(resumed, "Resuming ") || !strings.Contains(resumed, "Started worker "+name+".") {
		t.Errorf("ng start on the stopped worker printed:\n%s\nwant it to resume the harness and start", resumed)
	}
	if want := "Removed worker " + name + ".\n"; removed != want {
		t.Errorf("ng rm printed %q, want %q", removed, want)
	}
	if want := "No agent is named " + name + ", so there is nothing to remove.\n"; removedAgain != want {
		t.Errorf("a second ng rm printed %q, want %q", removedAgain, want)
	}
	if found, err := engine.FindAgent(t.Context(), name); err != nil || found.State != ng.ContainerMissing {
		t.Errorf("after ng rm the container is %q, %v; want it gone", found.State, err)
	}
}
