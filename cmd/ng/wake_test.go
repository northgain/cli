//go:build docker

package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/install"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/runner"
	"github.com/northgain/cli/internal/store"
)

// TestRun_AnIdleAgentReadsAMessageAndItsDraftIsNeverSent runs ng run over each pinned harness, whose prompt and stash ng reads from its screen,
// so an upgrade that draws them or sets a draft aside another way fails here. A harness with no stash ng uses is woken once its draft is cleared.
func TestRun_AnIdleAgentReadsAMessageAndItsDraftIsNeverSent(t *testing.T) {
	model := fakeModel(t)
	sent := time.Now() //nolint:forbidigo // the hub stamps its reads by a clock the test cannot set
	const draft = "half a thought"
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			a, home, start := newWorkerOnFakeModel(t, harness, model)
			engine, name := a.engine, a.name
			startOn(t, start, name, harness.ID())
			hub := start.Hubs.Hub
			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
			a.press(t, "-l", draft+ng.AsPaste(" of two\nlines"))
			var whole ng.Prompt
			hasStash := harness.StashKey() != ""
			if hasStash {
				a.press(t, "-l", ng.AsPaste(strings.Repeat("a long paste\n", 60)))
				asHarness(t, ng.Agent{Target: name}.Container(), "echo "+onePixelPNG+" | base64 -d > /tmp/shot.png")
				a.press(t, "-l", ng.AsPaste("/tmp/shot.png"))
				whole = a.waitForPrompt(t, harness, "[Image #", ng.Prompt.StashFree)
				// A chord someone began must not swallow the key.
				a.press(t, "C-x", string(harness.StashKey()))
				a.waitForPrompt(t, harness, "", func(p ng.Prompt) bool { return p.Empty() && !p.StashFree() })
				a.press(t, string(harness.StashKey()))
				a.waitForPrompt(t, harness, "", func(p ng.Prompt) bool { return p == whole })
			}
			stopHub(t, start.Hubs)
			changeStore(t, hub, func(s *store.Store) error {
				lead := ng.HubAgent{Target: "sender", Role: ng.RoleOrchestrator, TokenHash: ng.HashToken(ng.NewSecret("a made-up token"))}
				if err := errors.Join(s.PutAgent(t.Context(), lead, sent), s.SetOrchestrator(t.Context(), name, lead.Target)); err != nil {
					return err
				}
				_, err := s.Send(t.Context(), ng.HubMessage{Kind: ng.MessagePlain, From: lead.Target, To: name, Text: "Rebase on main.", SentAt: sent})
				return err //nolint:wrapcheck // the test only fails with it
			})
			// A second start brings the hub up again and changes nothing of the agent's.
			startOn(t, start, name, harness.ID())
			waitUntilAnswering(t, engine, hub)
			state := config.NewState(home)
			stop := runningNG(t, engine, home, start)

			if !hasStash {
				waitForHold(t, state, hub, ng.HeldByDraft)
				shown, err := engine.Screen(t.Context(), ng.Agent{Target: name}.Container(), ng.ScreenLook{Lines: 40})
				if err != nil || !strings.Contains(shown, draft) || strings.Contains(shown, ng.WakeLine()) {
					t.Errorf("the harness shows (%v), want the draft as it was:\n%s", err, shown)
				}
				a.press(t, "-N", "40", "BSpace")
			}
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.letAnswer(t)
			a.waitFor(t, ng.Activity{State: ng.AgentDone})
			if hasStash {
				a.waitForPrompt(t, harness, "", func(p ng.Prompt) bool { return p == whole })
			}
			stop()
			stopHub(t, start.Hubs)

			messages, _, err := openCopy(t, hub).OpenMessages(t.Context(), name, sent.Add(time.Hour))
			if err != nil || len(messages) != 1 || !messages[0].ReadAt.Before(sent.Add(time.Hour)) {
				t.Errorf("the hub holds %+v, %v; want the message read by the agent", messages, err)
			}
		})
	}
}

const onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func (a talkingAgent) waitForPrompt(t *testing.T, harness ng.Harness, text string, wanted func(ng.Prompt) bool) ng.Prompt {
	t.Helper()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	late := time.After(20 * time.Second)
	for {
		shown, err := a.engine.Screen(t.Context(), ng.Agent{Target: a.name}.Container(), ng.ScreenLook{Lines: 40, Styled: true})
		if err != nil {
			t.Fatal(err)
		}
		if prompt := harness.Prompt(shown); strings.Contains(shown, text) && wanted(prompt) {
			return prompt
		}
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("the prompt did not come to stand as wanted; the harness shows:\n%s", shown)
		}
	}
}

// runningNG has ng run serve start's hub, and returns what ends it, as the test's end does.
func runningNG(t *testing.T, engine docker.CLI, home string, start agent.Start) (stop func()) {
	t.Helper()
	hub, locks := start.Hubs.Hub, testDirs(home).Locks
	program, err := install.New(command.Runner{}).Running(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	running := make(chan struct{})
	files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
	listing := agent.List{Containers: engine, Waking: agent.Waking{Hub: hub}}
	reading := agent.Reading{Kinds: files, Containers: engine, Readers: engine, Cleanup: engine, Inspector: engine, Requests: engine, Hub: hub, Harnesses: harnesses(), Now: readerClock}
	go func() {
		ended <- runner.Runner{
			Hub:   hub,
			Watch: agent.Watch{List: listing, Changes: engine},
			Wake:  agent.Wake{Terminals: engine, Harnesses: harnesses(), Messages: engine, Secrets: engine, Hub: hub}, Work: engine,
			Start: start, Stop: agent.Stop{Locks: locks, Containers: engine, Requests: engine, Hub: hub, UserStops: config.NewState(home), Now: agenttest.StoppedAt}, Requests: engine,
			Remove: agent.Remove{Locks: locks, Hubs: start.Hubs, Requests: engine, UserStops: config.NewState(home), Reading: reading},
			Logs:   agent.Logs{Reading: reading, Screens: engine}, Diff: agent.Diff{Reading: reading},
			Workers: agent.Workers{List: listing, Heads: engine, Secrets: engine, Settings: files, Starts: locks, Requests: engine, Hub: hub, Harnesses: harnesses()},
			Locks:   locks, Holds: config.NewState(home), Reports: engine, Sightings: config.NewState(home), Program: program, Settings: files, Log: slog.New(slog.NewTextHandler(t.Output(), nil)),
			Now: time.Now, //nolint:forbidigo // it waits on real agents
		}.Run(ctx, func() { close(running) })
	}()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("ng run ended with %v", err)
		}
	})
	<-running
	return stop
}

func waitForHold(t *testing.T, state config.State, hub ng.Hub, want ng.HoldReason) {
	t.Helper()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	late := time.After(30 * time.Second)
	for {
		holds, err := state.WakeHolds(t.Context(), hub.Container)
		if err != nil {
			t.Fatal(err)
		}
		if len(holds) == 1 && holds[0].Reason == want {
			return
		}
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("ng run holds %+v, want one held by %s", holds, want)
		}
	}
}
