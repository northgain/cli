package cli

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_Attach(t *testing.T) {
	labelled := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"}.Labels()
	tests := []struct {
		name       string
		args       []string
		docker     agenttest.Docker
		noTerminal bool
		wantCode   int
		wantAttach bool
	}{
		{
			name:       "a running agent attaches and prints nothing",
			args:       []string{"attach", "scratch"},
			docker:     agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled, Status: "ready", Runs: true},
			wantCode:   exitOK,
			wantAttach: true,
		},
		{
			name: "a harness that quits while attached says how to start it again",
			args: []string{"attach", "scratch"},
			docker: agenttest.Docker{
				Container: ng.ContainerRunning, Labels: labelled, Status: "ready", Runs: true,
				QuitsWhileAttached: true, AttachErr: errors.New("docker exited with status 137"),
			},
			wantCode:   exitOK,
			wantAttach: true,
		},
		{
			name: "an attach that fails says why",
			args: []string{"attach", "scratch"},
			docker: agenttest.Docker{
				Container: ng.ContainerRunning, Labels: labelled, Status: "ready", Runs: true,
				AttachErr: errors.New("show the harness of ng-scratch: Error response from daemon: no such exec"),
			},
			wantCode:   exitError,
			wantAttach: true,
		},
		{name: "a missing agent lists the kinds", args: []string{"attach", "scratch"}, wantCode: exitError},
		{
			name:     "a stopped agent says how to start it",
			args:     []string{"attach", "scratch"},
			docker:   agenttest.Docker{Container: ng.ContainerStopped, Labels: labelled, Status: "ready"},
			wantCode: exitError,
		},
		{
			name:     "a running container with no harness says so",
			args:     []string{"attach", "scratch"},
			docker:   agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled},
			wantCode: exitError,
		},
		{
			name:       "no terminal is refused with exit 2",
			args:       []string{"attach", "scratch"},
			docker:     agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled, Status: "ready", Runs: true},
			noTerminal: true,
			wantCode:   exitCheckFoundWork,
		},
		{name: "a missing name is misuse", args: []string{"attach"}, wantCode: exitError},
		{name: "a name ng cannot use is refused", args: []string{"attach", "Scratch"}, wantCode: exitError},
		{name: "json is misuse", args: []string{"attach", "scratch", "--json"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var terminal *os.File
			if !tt.noTerminal {
				_, terminal = openTerminal(t)
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Terminal: terminal, Attach: agent.Attach{
				Kinds: agenttest.Kinds{"worker": "", "griller": ""}, Containers: &docker, Status: &docker, Terminal: &docker,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if attached := len(docker.Calls) > 0; attached != tt.wantAttach {
				t.Errorf("calls = %v, want an attach %t", docker.Calls, tt.wantAttach)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
