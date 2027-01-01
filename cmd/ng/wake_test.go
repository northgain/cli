//go:build docker

package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/runner"
	"github.com/northgain/cli/internal/store"
)

// TestRun_AnIdleAgentReadsAMessageOnceItsDraftIsCleared runs ng run over each pinned harness, whose prompt ng reads from its screen,
// so an upgrade that draws its prompt another way fails here.
func TestRun_AnIdleAgentReadsAMessageOnceItsDraftIsCleared(t *testing.T) {
	model := fakeModel(t)
	sent := time.Now() //nolint:forbidigo // the hub stamps its reads by a clock the test cannot set
	const draft = "half a thought"
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			engine, home, name, start := newWorkerOn(t, harness)
			start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: harness, files: model[harness.ID()]}}}
			startOn(t, start, name, harness.ID())
			hub, a := start.Hubs.Hub, talkingAgent{engine: engine, name: name}
			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
			a.press(t, "-l", draft)
			stopHub(t, start.Hubs)
			changeStore(t, hub, func(s *store.Store) error {
				_, err := s.Send(t.Context(), ng.HubMessage{Kind: ng.MessagePlain, From: "sender", To: name, Text: "Rebase on main.", SentAt: sent})
				return err //nolint:wrapcheck // the test only fails with it
			})
			// A second start brings the hub up again and changes nothing of the agent's.
			startOn(t, start, name, harness.ID())
			waitUntilAnswering(t, engine, hub)
			state := config.NewState(home)
			ctx, stop := context.WithCancel(t.Context())
			ended := make(chan error, 1)
			running := make(chan struct{})
			go func() {
				ended <- runner.Runner{
					Hub:   hub,
					Watch: agent.Watch{List: agent.List{Containers: engine, Waking: agent.Waking{Hub: hub}}, Changes: engine},
					Wake:  agent.Wake{Terminals: engine, Harnesses: harnesses(), Messages: engine, Secrets: engine, Hub: hub}, Messages: engine,
					Locks: testDirs(home).Locks, Holds: state, Log: slog.New(slog.NewTextHandler(t.Output(), nil)),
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

			waitForHold(t, state, hub, ng.HeldByDraft)
			shown, err := engine.Screen(t.Context(), ng.Agent{Target: name}.Container(), ng.ScreenLook{Lines: 40})
			if err != nil || !strings.Contains(shown, draft) || strings.Contains(shown, ng.WakeLine()) {
				t.Errorf("the harness shows (%v), want the draft as it was:\n%s", err, shown)
			}
			a.press(t, "-N", "30", "BSpace")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			// The model takes the file as it answers, and is let go again for its turn after the tool's.
			asHarness(t, ng.Agent{Target: name}.Container(), "while [ -e /tmp/answer ]; do sleep 0.05; done; touch /tmp/answer")
			a.waitFor(t, ng.Activity{State: ng.AgentDone})
			stop()
			stopHub(t, start.Hubs)

			messages, _, err := openCopy(t, hub).OpenMessages(t.Context(), name, sent.Add(time.Hour))
			if err != nil || len(messages) != 1 || messages[0].WokenAt.IsZero() || !messages[0].ReadAt.Before(sent.Add(time.Hour)) {
				t.Errorf("the hub holds %+v, %v; want the message woken for, and read by the agent", messages, err)
			}
		})
	}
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
