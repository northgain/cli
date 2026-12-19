package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_Start(t *testing.T) {
	running := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"}
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		keychain agenttest.Keychain
		// dockerfile is the worker kind's own Dockerfile, and is none when empty.
		dockerfile string
		wantCode   int
	}{
		{name: "a new agent prints each step and its time", args: []string{"start", "worker", "scratch"}, wantCode: exitOK},
		{name: "json prints the agent and the steps to stderr", args: []string{"start", "worker", "scratch", "--json"}, wantCode: exitOK},
		{
			name:     "a running agent is already running",
			args:     []string{"start", "worker", "scratch"},
			docker:   agenttest.Docker{ImageThere: true, NetworkThere: true, Container: ng.ContainerRunning, Labels: running.Labels(), Status: "ready", Runs: true},
			wantCode: exitOK,
		},
		{
			name:     "a stopped agent resumes its harness",
			args:     []string{"start", "worker", "scratch"},
			docker:   agenttest.Docker{ImageThere: true, NetworkThere: true, Container: ng.ContainerStopped, Labels: running.Labels(), Status: "ready"},
			wantCode: exitOK,
		},
		{name: "no login says how to log in", args: []string{"start", "worker", "scratch"}, keychain: agenttest.Keychain{}, wantCode: exitError},
		{name: "no login as json carries the diagnostic", args: []string{"start", "worker", "scratch", "--json"}, keychain: agenttest.Keychain{}, wantCode: exitError},
		{
			name:     "a refused login fails the start and says how to log in",
			args:     []string{"start", "worker", "scratch"},
			docker:   agenttest.Docker{Replies: map[string]ng.LoginReply{"acme": {Status: 401}}},
			wantCode: exitError,
		},
		{
			name:     "a provider that cannot be reached warns and starts the agent",
			args:     []string{"start", "worker", "scratch"},
			docker:   agenttest.Docker{Replies: map[string]ng.LoginReply{"acme": {Saw: "curl: (6) Could not resolve host: api.acme.test"}}},
			wantCode: exitOK,
		},
		{
			name:       "a kind with its own Dockerfile builds its image",
			args:       []string{"start", "worker", "scratch"},
			docker:     agenttest.Docker{ImageThere: true, NetworkThere: true},
			dockerfile: "FROM ng-base\nRUN apt-get install -y pandoc\n",
			wantCode:   exitOK,
		},
		{
			name:       "a Dockerfile that does not start FROM ng-base is refused naming the line",
			args:       []string{"start", "worker", "scratch"},
			dockerfile: "# tools\nFROM debian:trixie\n",
			wantCode:   exitError,
		},
		{name: "a harness that quits says so after its steps", args: []string{"start", "worker", "scratch"}, docker: agenttest.Docker{Harness: agenttest.Quits}, wantCode: exitError},
		{name: "an unknown kind is misuse listing the kinds", args: []string{"start", "writer", "scratch"}, wantCode: exitError},
		{name: "a missing name is misuse", args: []string{"start", "worker"}, wantCode: exitError},
		{name: "a name ng cannot use is refused", args: []string{"start", "worker", "Scratch"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			keychain := tt.keychain
			if keychain == nil {
				keychain = agenttest.Keychain{"fake.acme": "tok-s3cret"}
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Now: ticking(), Start: agent.Start{
				Settings: agenttest.AddedSettings(),
				Kinds:    agenttest.Kinds{"worker": {Prompt: "Work.\n", Dockerfile: tt.dockerfile}, "griller": {Prompt: "Grill.\n"}},
				Keychain: keychain, Locks: &agenttest.Locks{},
				Base: agenttest.Base(), Images: &docker, Docker: &docker, Containers: &docker, Sandbox: &docker, Status: &docker,
				Harnesses: []ng.Harness{agenttest.Harness{}}, Poll: time.Millisecond,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if bytes.Contains(stdout.Bytes(), []byte("s3cret")) || bytes.Contains(stderr.Bytes(), []byte("s3cret")) {
				t.Error("the output shows the login")
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// ticking is a clock that moves on 0.3 s each time it is read, so every step's time is known.
func ticking() func() time.Time {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	return func() time.Time {
		now = now.Add(300 * time.Millisecond)
		return now
	}
}

func TestElapsed(t *testing.T) {
	tests := []struct {
		took time.Duration
		want string
	}{
		{took: 340 * time.Millisecond, want: "0.3 s"},
		{took: 9940 * time.Millisecond, want: "9.9 s"},
		{took: 10 * time.Second, want: "10 s"},
		{took: 52400 * time.Millisecond, want: "52 s"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := elapsed(tt.took); got != tt.want {
				t.Errorf("elapsed(%v) = %q, want %q", tt.took, got, tt.want)
			}
		})
	}
}
