//go:build docker

package main

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/ng"
)

func TestHand_GivesARunningWorkerToAnOrchestratorAndTakesItBackInTheRealHub(t *testing.T) {
	harness := harnesses()[0]
	worker, home, start := newWorkerOnFakeModel(t, harness, fakeModel(t))
	engine, lead := worker.engine, worker.name+"-lead"
	t.Cleanup(func() {
		container := ng.Agent{Target: lead}.Container()
		if result, err := (command.Runner{}).Run(context.Background(), "docker", "container", "rm", "--force", container); err != nil {
			t.Errorf("remove %s: %v", container, result.Explain(err))
		}
	})
	files := config.New(testDirs(home).Config, ng.HarnessIDs(harnesses()))
	var said bytes.Buffer
	app := cli.App{Stdout: &said, Stderr: &said, Start: start, Hand: agent.Hand{Locks: testDirs(home).Locks, Kinds: files, Containers: engine, Hubs: start.Hubs, Teams: engine}}
	run := func(args ...string) {
		t.Helper()
		if code := app.Run(t.Context(), args); code != 0 {
			t.Fatalf("ng %q exited %d:\n%s", args, code, said.String())
		}
	}
	run("start", "worker", worker.name, "--harness", harness.ID())
	run("start", "orchestrator", lead, "--harness", harness.ID())
	waitUntilAnswering(t, engine, start.Hubs.Hub)
	before, err := engine.FindAgent(t.Context(), worker.name)
	if err != nil {
		t.Fatal(err)
	}

	run("hand", worker.name, lead)
	handed, handedErr := engine.HubWorkers(t.Context(), start.Hubs.Hub)
	run("hand", worker.name, "--back")
	back, backErr := engine.HubWorkers(t.Context(), start.Hubs.Hub)

	if handedErr != nil || len(handed) != 1 || handed[0].Target != worker.name || handed[0].Orchestrator != lead {
		t.Errorf("once handed over, the hub says %+v, %v; want the worker %s's", handed, handedErr, lead)
	}
	if backErr != nil || len(back) != 0 {
		t.Errorf("once taken back, the hub says %+v, %v; want no worker", back, backErr)
	}
	if after, err := engine.FindAgent(t.Context(), worker.name); err != nil || after.State != ng.ContainerRunning || !after.Started.Equal(before.Started) {
		t.Errorf("the worker is %s since %s, %v; want it running since %s", after.State, after.Started, err, before.Started)
	}
	stopHub(t, start.Hubs)
	kept := openCopy(t, start.Hubs.Hub)
	for _, target := range []string{worker.name, lead} {
		messages, _, err := kept.OpenMessages(t.Context(), target, before.Started.Add(time.Hour))
		if err != nil || len(messages) != 2 || slices.ContainsFunc(messages, func(m ng.HubMessage) bool { return m.From != ng.HubSender }) {
			t.Errorf("%s has %+v, %v; want to be told twice by the hub", target, messages, err)
		}
	}
}
