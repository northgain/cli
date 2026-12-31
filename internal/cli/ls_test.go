package cli

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_Ls(t *testing.T) {
	scratch := agenttest.Scratch()
	notes := ng.Agent{Target: "notes", Kind: "worker", Harness: "other"}
	broken := ng.Agent{Target: "42", Kind: "worker", Harness: "fake", Model: "large"}
	onTicket := ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true}
	agents := []ng.AgentContainer{
		{Name: "ng-api-42", Labels: onTicket.Labels(), State: ng.ContainerRunning},
		{Name: "ng-scratch", Labels: scratch.Labels(), State: ng.ContainerRunning},
		{Name: "ng-notes", Labels: notes.Labels(), State: ng.ContainerStopped},
		{Name: "ng-42", Labels: broken.Labels(), State: ng.ContainerStopped, ExitCode: 1},
	}
	hub := agenttest.Hub()
	reaching := []ng.AgentContainer{{Name: "ng-scratch", Labels: scratch.Labels(), State: ng.ContainerRunning}}
	withHub := append(slices.Clone(reaching), ng.AgentContainer{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy})
	doing := map[string]ng.Activity{
		"ng-api-42":  {State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea or coffee?"},
		"ng-scratch": {State: ng.AgentDone},
	}
	unread := map[string]error{"ng-api-42": errors.New("read the status of ng-api-42: docker is busy")}
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		locks    agent.RunnerLocks
		wantCode int
	}{
		{name: "agents are listed with their state", args: []string{"ls"}, docker: agenttest.Docker{Listed: agents}, wantCode: exitOK},
		{name: "agents as JSON are the same rows", args: []string{"ls", "--json"}, docker: agenttest.Docker{Listed: agents}, wantCode: exitOK},
		{name: "a question is on the line below its agent", args: []string{"ls"}, docker: agenttest.Docker{Listed: agents, Activities: doing}, wantCode: exitOK},
		{name: "a question as JSON says it is one", args: []string{"ls", "--json"}, docker: agenttest.Docker{Listed: agents, Activities: doing}, wantCode: exitOK},
		{name: "a status that cannot be read says why", args: []string{"ls"}, docker: agenttest.Docker{Listed: agents, ActivityErrs: unread}, wantCode: exitOK},
		{name: "a status that cannot be read says why as JSON", args: []string{"ls", "--json"}, docker: agenttest.Docker{Listed: agents, ActivityErrs: unread}, wantCode: exitOK},
		{name: "no agents says how to start one", args: []string{"ls"}, wantCode: exitOK},
		{name: "no agents as JSON is an empty list", args: []string{"ls", "--json"}, wantCode: exitOK},
		{name: "a list Docker cannot give says why", args: []string{"ls"}, docker: agenttest.Docker{ListErr: errors.New("list agents: docker is not running")}, wantCode: exitError},
		{name: "a hub and an ng run that are down each say their fix", args: []string{"ls"}, docker: agenttest.Docker{Listed: reaching}, locks: runs(false), wantCode: exitOK},
		{name: "a hub and an ng run that are down as JSON", args: []string{"ls", "--json"}, docker: agenttest.Docker{Listed: reaching}, locks: runs(false), wantCode: exitOK},
		{name: "a held agent says why", args: []string{"ls"}, docker: agenttest.Docker{Listed: withHub, Activities: doing}, locks: runs(true), wantCode: exitOK},
		{name: "a held agent says why as JSON", args: []string{"ls", "--json"}, docker: agenttest.Docker{Listed: withHub, Activities: doing}, locks: runs(true), wantCode: exitOK},
		{name: "an argument is misuse", args: []string{"ls", "scratch"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, List: agent.List{Containers: &docker, Waking: agent.Waking{Hub: hub, Locks: tt.locks, Holds: draftOfScratch{}}}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// runs is whether an ng run runs.
type runs bool

func (r runs) RunnerRuns(context.Context, string) (bool, error) { return bool(r), nil }

// draftOfScratch is a runner that holds scratch, whose prompt holds text that was not sent.
type draftOfScratch struct{}

func (draftOfScratch) WakeHolds(context.Context, string) ([]ng.WakeHold, error) {
	return []ng.WakeHold{{Target: "scratch", Reason: ng.HeldByDraft}}, nil
}
