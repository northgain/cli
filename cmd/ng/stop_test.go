//go:build docker

package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
)

func TestStopStartRm_StoppedWorkerResumesItsHarnessThenRmRemovesIt(t *testing.T) {
	engine, home, name, start := startedWorker(t, madeUpLogin)
	locks := lock.New(filepath.Join(home, "locks"))
	app := func(out *bytes.Buffer) cli.App {
		return cli.App{
			Stdout: out, Stderr: out, Start: start,
			List:   agent.List{Containers: engine},
			Stop:   agent.Stop{Locks: locks, Containers: engine},
			Remove: agent.Remove{Locks: locks, Containers: engine},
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

	listed := func() ng.AgentState {
		t.Helper()
		var rows []ng.ListedAgent
		if err := json.Unmarshal([]byte(run("ls", "--json")), &rows); err != nil {
			t.Fatalf("ng ls --json: %v", err)
		}
		for _, row := range rows {
			if row.Target == name {
				return row.State
			}
		}
		return ""
	}

	runningState := listed()
	stopped := run("stop", name)
	stoppedState := listed()
	stoppedAgain := run("stop", name)
	state, _, err := engine.FindAgent(t.Context(), name)
	if err != nil || state != ng.ContainerStopped {
		t.Fatalf("after ng stop the container is %q, %v; want it kept and stopped", state, err)
	}
	resumed := run("start", "worker", name)
	removed := run("rm", name, "--yes")
	removedAgain := run("rm", name, "--yes")
	removedState := listed()

	if runningState != ng.AgentRunning || stoppedState != ng.AgentStopped || removedState != "" {
		t.Errorf("ng ls said %q once started, %q once stopped and %q once removed; want running, stopped and no row",
			runningState, stoppedState, removedState)
	}
	if want := "Stopped worker " + name + "."; !strings.Contains(stopped, want) {
		t.Errorf("ng stop printed %q, want %q", stopped, want)
	}
	if want := "worker " + name + " is already stopped.\n"; stoppedAgain != want {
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
	if state, _, err := engine.FindAgent(t.Context(), name); err != nil || state != ng.ContainerMissing {
		t.Errorf("after ng rm the container is %q, %v; want it gone", state, err)
	}
}
