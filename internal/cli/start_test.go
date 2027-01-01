package cli

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestRun_Start(t *testing.T) {
	running := agenttest.Ready(agenttest.Scratch())
	running.ImageThere, running.NetworkThere = true, true
	stopped := running
	stopped.Container, stopped.Runs = ng.ContainerStopped, false
	orchestrating := agenttest.Ready(agenttest.Joined(ng.Agent{Target: "api-42", Kind: ng.OrchestratorKind, Harness: "fake", Model: "small", OnTicket: true}))
	orchestrating.ImageThere, orchestrating.NetworkThere, orchestrating.TicketStarted = true, true, true
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		keychain agenttest.Keychain
		// dockerfile is the worker kind's own Dockerfile, and is none when empty.
		dockerfile string
		// tracker defines the prefix api on this Mac when nil.
		tracker  *agenttest.Tracker
		wantCode int
	}{
		{name: "a new agent on a ticket gets it first and tells its tracker last", args: []string{"start", "worker", "api-42"}, wantCode: exitOK},
		{
			name: "a ticket its tracker cannot get is refused before anything is built", args: []string{"start", "worker", "api-42"},
			tracker:  failingGet(errors.New("fake get api-42: no issue 42 in northgain/monorepo")),
			wantCode: exitError,
		},
		{
			name: "a ticket whose tracker is not installed as json says to install it", args: []string{"start", "worker", "api-42", "--json"},
			tracker: failingGet(fmt.Errorf("fake get api-42: %w: no script at /home/dev/.config/ng/trackers/fake/ng-tracker", ng.ErrTrackerNotInstalled)), wantCode: exitError,
		},
		{
			name: "an outdated tracker on this Mac warns and starts the agent", args: []string{"start", "worker", "api-42"},
			tracker: outdatedTracker(), wantCode: exitOK,
		},
		{
			name: "an outdated tracker on this Mac as json carries the warning", args: []string{"start", "worker", "api-42", "--json"},
			tracker: outdatedTracker(), wantCode: exitOK,
		},
		{name: "a ticket with open children and no kind starts an orchestrator", args: []string{"start", "api-42"}, tracker: withChildren(true), wantCode: exitOK},
		{name: "a ticket with no open children and no kind starts a worker", args: []string{"start", "api-42"}, tracker: withChildren(false), wantCode: exitOK},
		{name: "no kind as json gives the kind picked and why", args: []string{"start", "api-42", "--json"}, tracker: withChildren(true), wantCode: exitOK},
		{
			name: "a ticket that has an agent starts it again with no kind and looks nothing up", args: []string{"start", "api-42"},
			docker: orchestrating, tracker: withChildren(false), wantCode: exitOK,
		},
		{
			name: "children that cannot be read start nothing and say how to name the kind", args: []string{"start", "api-42"},
			tracker: unreadChildren(), wantCode: exitError,
		},
		{name: "a name with no kind is misuse showing the command with one", args: []string{"start", "scratch"}, wantCode: exitError},
		{name: "nothing to start is misuse", args: []string{"start"}, wantCode: exitError},
		{name: "a new agent prints each step and its time", args: []string{"start", "worker", "scratch"}, wantCode: exitOK},
		{name: "an orchestrator on a name starts on the prompt built into ng", args: []string{"start", "orchestrator", "checkout"}, wantCode: exitOK},
		{name: "no repo clones nothing", args: []string{"start", "worker", "scratch", "--no-repo"}, wantCode: exitOK},
		{name: "a repo ng does not work on is refused", args: []string{"start", "worker", "scratch", "--repo", "web"}, wantCode: exitError},
		{name: "a repo and no repo is misuse", args: []string{"start", "worker", "scratch", "--repo", "monorepo", "--no-repo"}, wantCode: exitError},
		{name: "all repos clones every repo", args: []string{"start", "worker", "scratch", "--all-repos"}, wantCode: exitOK},
		{name: "all repos and a repo is misuse", args: []string{"start", "worker", "scratch", "--all-repos", "--repo", "monorepo"}, wantCode: exitError},
		{name: "all repos and no repo is misuse", args: []string{"start", "worker", "scratch", "--no-repo", "--all-repos"}, wantCode: exitError},
		{name: "a repo and no repo set false clones the repo", args: []string{"start", "worker", "scratch", "--repo", "monorepo", "--no-repo=false"}, wantCode: exitOK},
		{name: "a main repo on a ticket is refused", args: []string{"start", "worker", "api-42", "--main", "monorepo"}, wantCode: exitError},
		{name: "a main repo and no repo is misuse", args: []string{"start", "worker", "scratch", "--main", "monorepo", "--no-repo"}, wantCode: exitError},
		{name: "an empty main repo and no repo clones none", args: []string{"start", "worker", "scratch", "--main", "", "--no-repo"}, wantCode: exitOK},
		{name: "json prints the agent and the steps to stderr", args: []string{"start", "worker", "scratch", "--json"}, wantCode: exitOK},
		{
			name:     "a running agent is already running",
			args:     []string{"start", "worker", "scratch"},
			docker:   running,
			wantCode: exitOK,
		},
		{
			name:     "a stopped agent resumes its harness",
			args:     []string{"start", "worker", "scratch"},
			docker:   stopped,
			wantCode: exitOK,
		},
		{name: "no login says how to log in", args: []string{"start", "worker", "scratch"}, keychain: agenttest.Keychain{}, wantCode: exitError},
		{
			name: "a malformed login says it is malformed", args: []string{"start", "worker", "scratch"},
			keychain: agenttest.Keychain{"fake.acme": "not-a-token"}, wantCode: exitError,
		},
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
			dockerfile: "ARG BASE\nFROM ${BASE}\nRUN apt-get install -y pandoc\n",
			wantCode:   exitOK,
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
			tracker := tt.tracker
			if tracker == nil {
				tracker = agenttest.TicketTracker()
			}
			hubs := agenttest.HubUp(agenttest.Hub())
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Now: ticking(), Start: agent.Start{
				Settings: agenttest.AddedSettings(),
				Kinds:    agenttest.Kinds{"worker": {Prompt: "Work.\n", Dockerfile: tt.dockerfile}, "griller": {Prompt: "Grill.\n"}, "orchestrator": {BuiltInPrompt: "Orchestrate.\n"}},
				Keychain: keychain, Locks: &agenttest.Locks{},
				Base: agenttest.Base(), Images: &docker, Docker: &docker, Containers: &docker, Sandbox: &docker, Status: &docker, Secrets: &docker, UserStops: &agenttest.UserStops{},
				Harnesses: []ng.Harness{ngtest.Harness{}}, Poll: time.Millisecond,
				Tickets: agent.Tickets{Mirrors: agent.Mirrors{Git: tracker, Locks: tracker, Dir: agenttest.MirrorsDir}, Files: tracker, Trackers: tracker, Seeds: tracker, Tokens: &agenttest.Tokens{}},
				Hubs:    agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Images: hubs, Containers: hubs, Store: hubs, Networks: &docker, Members: &docker}, HubTokens: agenttest.HubTokens{}, Apps: agenttest.Apps{},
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

// withChildren is a tracker whose ticket api-42 has one child, open or closed, under which a grandchild is open.
func withChildren(open bool) *agenttest.Tracker {
	tracker := agenttest.TicketTracker()
	tracker.Tree = []ng.TicketChild{
		{Ticket: "api-43", Title: "A part", Open: open, Parent: "api-42", Blockers: []string{}},
		{Ticket: "api-44", Title: "A part of it", Open: true, Parent: "api-43", Blockers: []string{}},
	}
	return tracker
}

// unreadChildren is an outdated tracker whose script has no children command.
func unreadChildren() *agenttest.Tracker {
	tracker := outdatedTracker()
	tracker.ChildrenErr = errors.New("fake children api-42: usage: ng-tracker get|start <ticket>")
	return tracker
}

// failingGet is a tracker whose get fails with err.
func failingGet(err error) *agenttest.Tracker {
	tracker := agenttest.TicketTracker()
	tracker.GetErr = err
	return tracker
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

// outdatedTracker is TicketTracker with its script on this Mac one an older ng installed.
func outdatedTracker() *agenttest.Tracker {
	tracker := agenttest.TicketTracker()
	tracker.Seeds = agenttest.OutdatedSeed()
	return tracker
}
