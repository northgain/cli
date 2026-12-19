package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"golang.org/x/term"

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
			name:       "no terminal is refused with exit 2",
			args:       []string{"attach", "scratch"},
			docker:     agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled, Status: "ready", Runs: true},
			noTerminal: true,
			wantCode:   exitCheckFoundWork,
		},
		{name: "a missing name is misuse", args: []string{"attach"}, wantCode: exitError},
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
				Kinds: agenttest.Kinds{"worker": {}, "griller": {}}, Containers: &docker, Status: &docker, Terminal: &docker,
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

func TestRun_AttachPutsBackATerminalTheAttachLeftRaw(t *testing.T) {
	_, terminal := openTerminal(t)
	before, err := term.GetState(int(terminal.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	docker := agenttest.Docker{Container: ng.ContainerRunning, Labels: ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake"}.Labels(), Runs: true}
	app := App{Terminal: terminal, Attach: agent.Attach{
		Kinds: agenttest.Kinds{}, Containers: &docker, Status: &docker, Terminal: killedAttach{terminal: terminal},
	}}

	app.Run(t.Context(), []string{"attach", "scratch"})

	after, err := term.GetState(int(terminal.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if *after != *before {
		t.Error("the terminal was left in raw mode")
	}
}

// killedAttach is a docker killed while attached, which leaves the terminal raw.
type killedAttach struct {
	terminal *os.File
}

func (k killedAttach) Attach(context.Context, string) error {
	if _, err := term.MakeRaw(int(k.terminal.Fd())); err != nil {
		return err //nolint:wrapcheck // a fake stands for the adapter
	}
	return context.Canceled
}
