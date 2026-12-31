//go:build docker

package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/ng"
)

// TestHarness_CallsTheHubFromItsFirstPrompt pins how each pinned harness connects to an MCP server, so an upgrade that asks about it,
// keeps its token in a file or leaves its tools out of the first request fails here.
func TestHarness_CallsTheHubFromItsFirstPrompt(t *testing.T) {
	model := fakeModel(t)
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			engine, _, name, start := newWorkerOn(t, harness)
			start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: harness, files: model[harness.ID()]}}}
			startOn(t, start, name, harness.ID())
			a := talkingAgent{engine: engine, name: name}
			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})

			a.say(t, "please list your team")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.letAnswer(t)
			a.waitFor(t, ng.Activity{State: ng.AgentDone})

			container := ng.Agent{Target: name}.Container()
			if holding := asHarness(t, container, `grep -rlF "$`+ng.HubTokenEnv+`" "$HOME" || true`); strings.TrimSpace(holding) != "" {
				t.Errorf("the hub token is in the files:\n%s", holding)
			}
			stopHub(t, start.Hubs)
			calls, err := openCopy(t, start.Hubs.Hub).Calls(t.Context())
			if err != nil || !slices.ContainsFunc(calls, func(c ng.AuditedCall) bool {
				return c.Caller == name && c.Tool == "ng_siblings" && strings.Contains(c.Output, "workers")
			}) {
				t.Errorf("the hub's calls are %+v, %v; want ng_siblings called by %s and answered", calls, err, name)
			}
		})
	}
}

// noHubImage is a Docker that has no image of the hub and cannot build one, so every start leaves the hub down.
type noHubImage struct{ docker.CLI }

func (noHubImage) ImageExists(context.Context, ng.Image) (bool, error) { return false, nil }

func (noHubImage) BuildImage(context.Context, ng.Image, func(string)) error {
	return errors.New("the test keeps the hub down")
}

func TestHarness_ComesUpAndAnswersWhileTheHubIsDown(t *testing.T) {
	model := fakeModel(t)
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			engine, _, name, start := newWorkerOn(t, harness)
			start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: harness, files: model[harness.ID()]}}}
			start.Hubs.Images = noHubImage{engine}

			startOn(t, start, name, harness.ID())

			if hub, err := engine.FindHub(t.Context(), start.Hubs.Hub); err != nil || hub.State != ng.ContainerMissing {
				t.Fatalf("the hub is %+v, %v; want none, or this proves nothing", hub, err)
			}
			a := talkingAgent{engine: engine, name: name}
			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
			a.say(t, "hello")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.waitFor(t, ng.Activity{State: ng.AgentDone})
		})
	}
}
