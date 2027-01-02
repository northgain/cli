//go:build docker

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

// TestApprove_AStopWaitsInTheRealHubUntilTheUserSaysYes is the one test of the setting from config.toml to the message the orchestrator gets.
func TestApprove_AStopWaitsInTheRealHubUntilTheUserSaysYes(t *testing.T) {
	harness := harnesses()[0]
	worker, home, start := newWorkerOnFakeModel(t, harness, fakeModel(t))
	engine, hub, lead := worker.engine, start.Hubs.Hub, worker.name+"-lead"
	removeAtEnd(t, "container", "rm", "--force", ng.Agent{Target: lead}.Container())
	settings := filepath.Join(testDirs(home).Config, "config.toml")
	written, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, bytes.Replace(written, []byte("[agents]\n"), []byte("[agents]\napprove_requests = true\n"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	app := cli.App{
		Stdout: &said, Stderr: &said, Start: start, List: agent.List{Containers: engine, Approvals: engine, Waking: agent.Waking{Hub: hub, Locks: testDirs(home).Locks, Holds: config.NewState(home)}},
		Decide: agent.Decide{Hub: hub, Containers: engine, Approvals: engine, Runner: testDirs(home).Locks, Now: time.Now}, //nolint:forbidigo // it waits on real agents
	}
	run := func(args ...string) string {
		t.Helper()
		said.Reset()
		if code := app.Run(t.Context(), args); code != 0 {
			t.Fatalf("ng %q exited %d:\n%s", args, code, said.String())
		}
		return said.String()
	}
	run("start", "worker", worker.name, "--harness", harness.ID())
	run("start", "orchestrator", lead, "--harness", harness.ID())
	waitUntilAnswering(t, engine, hub)
	stopHub(t, start.Hubs)
	asked := time.Now() //nolint:forbidigo // the hub counts a request's age by a clock the test cannot set
	changeStore(t, hub, func(s *store.Store) error {
		agents, err := s.Agents(t.Context())
		at := slices.IndexFunc(agents, func(a ng.HubAgent) bool { return a.Target == lead })
		if err != nil || at < 0 {
			return errors.Join(err, errors.New("the hub does not know the orchestrator"))
		}
		if err := s.SetOrchestrator(t.Context(), worker.name, lead); err != nil {
			return err //nolint:wrapcheck // the test only fails with it
		}
		_, err = s.AddRequest(t.Context(), ng.HubRequest{
			Key: strings.Repeat("0123abcd", 4), Orchestrator: lead, OrchestratorToken: agents[at].TokenHash, Worker: worker.name, Action: ng.RequestStop, MadeAt: asked,
		})
		return err //nolint:wrapcheck // the test only fails with it
	})
	// A second start brings the hub up again and changes nothing of the agent's.
	run("start", "worker", worker.name, "--harness", harness.ID())
	waitUntilAnswering(t, engine, hub)
	stop := runningNG(t, engine, home, start)

	waitUntil(t, "the request waits for the user", func() bool {
		waiting, err := engine.HubApprovals(t.Context(), hub)
		return err == nil && len(waiting) == 1
	})
	before, beforeErr := engine.FindAgent(t.Context(), worker.name)
	listed := run("ls")
	run("approve", "--yes")
	waitUntil(t, "the worker is stopped", func() bool {
		found, err := engine.FindAgent(t.Context(), worker.name)
		return err == nil && found.State == ng.ContainerStopped
	})
	waitUntil(t, "the request is answered, so no one can take it", func() bool {
		_, err := engine.TakeRequest(t.Context(), hub, strings.Repeat("0123abcd", 4), false)
		return err != nil
	})
	stop()
	stopHub(t, start.Hubs)

	if beforeErr != nil || before.State != ng.ContainerRunning || !strings.Contains(listed, "asks to stop worker "+worker.name+": ng approve 0123abcd") {
		t.Errorf("before the yes the worker is %q, %v, and ng ls says:\n%s\nwant it running and the request listed", before.State, beforeErr, listed)
	}
	messages, _, err := openCopy(t, hub).OpenMessages(t.Context(), lead, asked.Add(time.Hour))
	if err != nil || !slices.ContainsFunc(messages, func(m ng.HubMessage) bool {
		return m.From == ng.HubSender && strings.Contains(m.Text, "The user said yes") && strings.Contains(m.Text, "Stopped worker "+worker.name)
	}) {
		t.Errorf("the orchestrator has %+v, %v; want to be told that the user said yes and what came of it", messages, err)
	}
}

func waitUntil(t *testing.T, what string, holds func() bool) {
	t.Helper()
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	late := time.After(90 * time.Second)
	for !holds() {
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("waited in vain until %s", what)
		}
	}
}
