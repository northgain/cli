package cli

import (
	"bytes"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_Stop(t *testing.T) {
	running := agenttest.Ready(agenttest.Scratch())
	tests := []struct {
		name      string
		args      []string
		docker    agenttest.Docker
		held      string
		wantCode  int
		wantCalls []string
	}{
		{
			name:      "a running agent is stopped and says how to start it again",
			args:      []string{"stop", "scratch"},
			docker:    running,
			wantCode:  exitOK,
			wantCalls: []string{"stop ng-scratch"},
		},
		{
			name:      "a running agent as JSON lists what was done",
			args:      []string{"stop", "scratch", "--json"},
			docker:    running,
			wantCode:  exitOK,
			wantCalls: []string{"stop ng-scratch"},
		},
		{name: "a stopped agent is already stopped", args: []string{"stop", "scratch"}, docker: agenttest.Docker{Container: ng.ContainerStopped, Labels: agenttest.Scratch().Labels()}, wantCode: exitOK},
		{name: "a missing agent has nothing to stop", args: []string{"stop", "scratch"}, wantCode: exitOK},
		{name: "a missing agent as JSON is not found", args: []string{"stop", "scratch", "--json"}, wantCode: exitOK},
		{
			name:     "an agent another ng is changing is refused",
			args:     []string{"stop", "scratch"},
			docker:   running,
			held:     "scratch",
			wantCode: exitError,
		},
		{name: "a missing name is misuse", args: []string{"stop"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Stop: agent.Stop{Locks: &agenttest.Locks{Held: tt.held}, Containers: &docker, UserStops: &agenttest.UserStops{}, Now: ticking()}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !slices.Equal(docker.Calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", docker.Calls, tt.wantCalls)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
