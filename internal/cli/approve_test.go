package cli

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

var errHubBusy = errors.New("the hub is busy")

// twoWait is a stop and a start that wait for the user.
func twoWait() []ng.Approval {
	stop := agenttest.WaitsFor(ng.RequestStop, ng.ApprovalDetails{Running: true, Harness: "fake"})
	start := agenttest.WaitsFor(ng.RequestStart, ng.ApprovalDetails{New: true, Harness: "fake", Repos: []string{"api"}, Main: "api"})
	start.Key = "f" + start.Key[1:]
	return []ng.Approval{stop, start}
}

func TestRun_ApproveAndDecline(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		waiting  int
		wantCode int
		wantCall string
		// stopped means no ng run is there.
		stopped bool
	}{
		{name: "approve lets the only one", args: []string{"approve", "--yes"}, waiting: 1, wantCode: exitOK, wantCall: "decide-request true"},
		{name: "approve an unknown ID as JSON", args: []string{"approve", "ff123456", "--yes", "--json"}, waiting: 2, wantCode: exitError},
		{name: "approve by its ID as JSON", args: []string{"approve", "f1234567", "--yes", "--json"}, waiting: 2, wantCode: exitOK, wantCall: "decide-request true"},
		{name: "approve with no one to ask exits 2", args: []string{"approve"}, waiting: 1, wantCode: exitCheckFoundWork},
		{name: "approve lists them when more than one waits", args: []string{"approve", "--yes"}, waiting: 2, wantCode: exitError},
		{name: "approve with none waiting", args: []string{"approve"}, wantCode: exitOK},
		{name: "decline asks nothing", args: []string{"decline"}, waiting: 1, wantCode: exitOK, wantCall: "decide-request false"},
		{name: "approve with no ng run warns", args: []string{"approve", "--yes"}, waiting: 1, stopped: true, wantCode: exitOK, wantCall: "decide-request true"},
		{name: "decline takes no yes", args: []string{"decline", "--yes"}, waiting: 1, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := &agenttest.Docker{Waiting: twoWait()[:tt.waiting]}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Decide: agent.Decide{Hub: agenttest.Hub(), Containers: agenttest.HubUp(agenttest.Hub()), Approvals: docker, Runner: runs(!tt.stopped), Now: agenttest.StoppedAt}}

			code := app.Run(t.Context(), tt.args)

			var want []string
			if tt.wantCall != "" {
				want = []string{tt.wantCall}
			}
			if code != tt.wantCode || !slices.Equal(docker.Calls, want) {
				t.Errorf("exit code = %d with the calls %q, want %d and %q", code, docker.Calls, tt.wantCode, want)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_LsShowsWhatWaitsForTheUserBelowItsOrchestrator(t *testing.T) {
	hub := agenttest.Hub()
	for name, tt := range map[string]struct {
		args   []string
		unread error
	}{"as text": {args: []string{"ls"}}, "as JSON": {args: []string{"ls", "--json"}}, "not read": {args: []string{"ls"}, unread: errHubBusy}} {
		t.Run(name, func(t *testing.T) {
			lead := agenttest.LeadOn(agenttest.Lead)
			docker := &agenttest.Docker{Waiting: twoWait(), WaitingErr: tt.unread, Listed: []ng.AgentContainer{
				{Name: lead.Container(), Labels: lead.Labels(), State: ng.ContainerRunning},
				{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy},
			}}
			if tt.unread != nil {
				docker.Waiting = nil
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, List: agent.List{Containers: docker, Waking: agent.Waking{Hub: hub, Locks: runs(true), Holds: draftOfScratch{}}, Approvals: docker}}

			if code := app.Run(t.Context(), tt.args); code != exitOK {
				t.Errorf("exit code = %d, want %d: %s", code, exitOK, stderr.String())
			}

			golden(t, "stdout", stdout.Bytes())
		})
	}
}
