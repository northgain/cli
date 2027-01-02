package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func hubApp(stdout, stderr *bytes.Buffer, docker *agenttest.Docker, hubs *agenttest.Hubs, hub ng.Hub, launchd *ngtest.Launchd) App {
	place := ngtest.LaunchAgentPlace()
	launchAgents := agent.LaunchAgents{Place: place, Own: place.For(hub.Line, "/tmp/ng-1/ng"), Launchd: launchd}
	return App{Stdout: stdout, Stderr: stderr, Hub: Hub{
		Status: agent.HubStatus{Hub: hub, Containers: docker, LaunchAgents: launchAgents},
		Stop:   agent.HubStop{Hubs: agent.Hubs{Hub: hub, Locks: hubs, Images: hubs, Containers: hubs, Store: hubs, Networks: docker, Members: docker, LaunchAgents: launchAgents}},
		Logs:   agent.HubLogs{Hub: hub, Logs: hubs},
		Ping: func(_ context.Context, address string) error {
			if address != defaultHubAddress() {
				return errors.New("no hub at " + address)
			}
			return nil
		},
	}}
}

func TestRun_Hub(t *testing.T) {
	release := agenttest.Hub()
	build := ng.HubFor("(devel)", release.Image)
	other := ng.HubFor("(devel)", ng.Image{Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM other\n"}}})
	answering := ng.AgentContainer{Name: release.Container, Labels: release.Labels(), State: ng.ContainerRunning, Image: release.Image.Tag(), Health: ng.HealthHealthy}
	otherHub := ng.AgentContainer{Name: other.Container, Labels: other.Labels(), State: ng.ContainerStopped, Image: other.Image.Tag()}
	place := ngtest.LaunchAgentPlace()
	others := &ngtest.Launchd{Others: []ng.InstalledLaunchAgent{
		{Label: place.For(ng.BuildHub, "/tmp/ng-2/ng").Label, Program: "/tmp/ng-2/ng", Loaded: true},
		{Label: place.For(ng.BuildHub, "/tmp/ng-3/ng").Label},
	}}
	tests := []struct {
		name   string
		args   []string
		hub    ng.Hub
		docker agenttest.Docker
		hubs   *agenttest.Hubs
		// launchd keeps the hub's ng run going when it is nil.
		launchd  *ngtest.Launchd
		wantCode int
	}{
		{name: "status of a hub that answers", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering}}, wantCode: exitOK},
		{name: "status lists the hubs of other builds", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering, otherHub}, OtherNetworks: []string{"ng-hub-network-85caed177f70b473", "ng-hub-network-0123456789abcdef"}}, wantCode: exitOK},
		{name: "status lists the LaunchAgents of other builds", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering}}, launchd: others, wantCode: exitOK},
		{name: "status with LaunchAgents it cannot list warns", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering}}, launchd: &ngtest.Launchd{FindErr: errors.New("look for LaunchAgents: permission denied")}, wantCode: exitOK},
		{name: "status as json", args: []string{"hub", "status", "--json"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering, otherHub}, OtherNetworks: []string{"ng-hub-network-85caed177f70b473"}}, launchd: others, wantCode: exitOK},
		{name: "status of no hub says what brings it up", args: []string{"hub", "status"}, wantCode: exitOK},
		{name: "status of a hub that does not answer fails", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{{Name: release.Container, Labels: release.Labels(), State: ng.ContainerRunning, Image: release.Image.Tag(), Health: ng.HealthUnhealthy}}}, wantCode: exitError},
		{name: "status with docker down says so", args: []string{"hub", "status", "--json"}, docker: agenttest.Docker{ListErr: errors.New("Cannot connect to the Docker daemon")}, wantCode: exitError},
		{name: "logs prints each line", args: []string{"hub", "logs", "-f"}, hubs: &agenttest.Hubs{Container: ng.HubContainer{State: ng.ContainerRunning}, Logged: []string{`time=2026-12-31T09:00:00Z level=INFO msg="serving"`}}, wantCode: exitOK},
		{name: "logs of no hub says so", args: []string{"hub", "logs"}, wantCode: exitOK},
		{name: "stop keeps the hub of a release", args: []string{"hub", "stop"}, hubs: agenttest.HubUp(release), wantCode: exitOK},
		{name: "stop of a stopped hub changes nothing", args: []string{"hub", "stop"}, wantCode: exitOK},
		{name: "stop removes the hub of a build", args: []string{"hub", "stop"}, hub: build, hubs: agenttest.HubUp(build), wantCode: exitOK},
		{name: "ping exits 0 when the hub answers", args: []string{"hub", "ping"}, wantCode: exitOK},
		{name: "ping fails when nothing answers", args: []string{"hub", "ping", "--address", "127.0.0.1:1"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hub := tt.hub
			if hub.Container == "" {
				hub = release
			}
			hubs := tt.hubs
			if hubs == nil {
				hubs = &agenttest.Hubs{}
			}
			launchd := tt.launchd
			if launchd == nil {
				launchd = ngtest.KeptGoing()
			}
			var stdout, stderr bytes.Buffer

			code := hubApp(&stdout, &stderr, &tt.docker, hubs, hub, launchd).Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// hubStore is a hub's store, which the hidden commands ng runs in the hub's container change.
type hubStore struct {
	request  ng.HubRequest
	path     string
	agents   []ng.HubAgent
	pending  []ng.PendingMessages
	unclosed []ng.UnclosedMessage
	workers  []ng.HubWorker
	reported string
	over     ng.Handover
	// needsYes, shown and approved are what the commands on a request kept of the user's yes.
	needsYes bool
	shown    string
	approved *bool
}

func (s *hubStore) open(_ context.Context, path string, use func(HubStore) error) error {
	s.path = path
	return use(s)
}

func (s *hubStore) Agents(context.Context) ([]ng.HubAgent, error) { return s.agents, nil }

func (s *hubStore) Workers(context.Context) ([]ng.HubWorker, error) { return s.workers, nil }

// HandWorker keeps what it was asked, and refuses a worker it does not know.
func (s *hubStore) HandWorker(_ context.Context, over ng.Handover, at time.Time) (bool, error) {
	if at.IsZero() {
		return false, errors.New("no time was given")
	}
	s.over = over
	return slices.Contains(s.agents, over.Worker), nil
}

func (s *hubStore) PutAgent(_ context.Context, agent ng.HubAgent, at time.Time) error {
	if at.IsZero() {
		return errors.New("no time was given")
	}
	s.agents = append(s.agents, agent)
	return nil
}

func (s *hubStore) RemoveAgent(_ context.Context, agent ng.HubAgent, at time.Time) error {
	if at.IsZero() {
		return errors.New("no time was given")
	}
	s.agents = slices.DeleteFunc(s.agents, func(a ng.HubAgent) bool { return a.Target == agent.Target && a.TokenHash == agent.TokenHash })
	return nil
}

func (s *hubStore) TakeRequest(_ context.Context, key string, needsYes bool, at time.Time) (ng.HubRequest, bool, error) {
	if at.IsZero() {
		return ng.HubRequest{}, false, errors.New("no time was given")
	}
	s.needsYes = needsYes
	return s.request, key == s.request.Key, nil
}

func (s *hubStore) ShowRequest(_ context.Context, key, shown string, at time.Time) error {
	if at.IsZero() || key != s.request.Key {
		return errors.New("no such request, or no time")
	}
	s.shown = shown
	return nil
}

// Approvals is the request of the tests once it was shown.
func (s *hubStore) Approvals(_ context.Context, at time.Time) ([]ng.Approval, error) {
	if at.IsZero() {
		return nil, errors.New("no time was given")
	}
	if s.shown == "" {
		return nil, nil
	}
	return []ng.Approval{{HubRequest: s.request, Shown: s.shown}}, nil
}

func (s *hubStore) DecideRequest(_ context.Context, key string, yes bool, at time.Time) (bool, error) {
	if at.IsZero() {
		return false, errors.New("no time was given")
	}
	if key == s.request.Key {
		s.approved = &yes
	}
	return key == s.request.Key, nil
}

// BeginRequest says back how the request found its worker, with how the request of the tests stands.
func (s *hubStore) BeginRequest(_ context.Context, key string, run ng.WorkerRun, _ time.Time) (ng.RequestStanding, bool, error) {
	return ng.RequestStanding{LastRun: run.Started, WasRunning: run.Running, Stands: true}, key == s.request.Key, nil
}

// LinkWorker refuses every worker but the request's, as a store whose request is gone does.
func (s *hubStore) LinkWorker(_ context.Context, key string, token ng.TokenHash, at time.Time) (bool, error) {
	return key == s.request.Key && !token.IsZero() && !at.IsZero(), nil
}

func (s *hubStore) AnswerRequest(_ context.Context, key, answer string, _ time.Time) (bool, error) {
	if key != s.request.Key {
		return false, nil
	}
	s.request.Answer = answer
	return true, nil
}

func (s *hubStore) MarkWoken(_ context.Context, recipient string, messages ng.WakeFor, at time.Time) error {
	if at.IsZero() {
		return errors.New("no time was given")
	}
	s.pending = slices.DeleteFunc(s.pending, func(p ng.PendingMessages) bool { return p.Target == recipient && p.Newest <= messages.Newest })
	s.unclosed = slices.DeleteFunc(s.unclosed, func(m ng.UnclosedMessage) bool { return m.To == recipient && m.ID <= messages.Chased })
	return nil
}

func (s *hubStore) ReportMessage(_ context.Context, _ int64, text string, at time.Time) error {
	if at.IsZero() {
		return errors.New("no time was given")
	}
	s.reported = text
	return nil
}

// WatchWork shows what is pending and the open request, then nothing more until ctx ends.
func (s *hubStore) WatchWork(ctx context.Context, _ time.Duration, show func(ng.HubWork) error) error {
	work := ng.HubWork{Pending: s.pending, Unclosed: s.unclosed, Workers: s.workers}
	if s.request.Key != "" {
		work.Requests = []string{s.request.Key}
	}
	if err := show(work); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // only its end matters
}

func TestRun_HubMembers(t *testing.T) {
	hash := ng.HashToken(ng.NewSecret("a token"))
	worker := ng.HubAgent{Target: "api-42", Role: ng.RoleWorker, TokenHash: hash}
	tests := []struct {
		name     string
		args     []string
		known    []ng.HubAgent
		want     []ng.HubAgent
		wantCode int
	}{
		{name: "agents lists what the store knows as JSON", args: []string{"hub", "agents", "--store", "/data/hub.db"}, known: []ng.HubAgent{worker}, want: []ng.HubAgent{worker}, wantCode: exitOK},
		{name: "agents of an empty store is an empty list", args: []string{"hub", "agents", "--store", "/data/hub.db"}, wantCode: exitOK},
		{name: "join makes the agent known", args: []string{"hub", "join", "api-42", "--role", "worker", "--token-hash", hash.String(), "--store", "/data/hub.db"}, want: []ng.HubAgent{worker}, wantCode: exitOK},
		{name: "join refuses a role the hub does not give", args: []string{"hub", "join", "api-42", "--role", "review", "--token-hash", hash.String(), "--store", "/data/hub.db"}, wantCode: exitError},
		{name: "join refuses a hash that is not one", args: []string{"hub", "join", "api-42", "--role", "worker", "--token-hash", "secret", "--store", "/data/hub.db"}, wantCode: exitError},
		{name: "join refuses a name no agent may have", args: []string{"hub", "join", "../api", "--role", "worker", "--token-hash", hash.String(), "--store", "/data/hub.db"}, wantCode: exitError},
		{name: "leave revokes the token it names", args: []string{"hub", "leave", "api-42", "--token-hash", hash.String(), "--store", "/data/hub.db"}, known: []ng.HubAgent{worker}, wantCode: exitOK},
		{name: "leave keeps a token it does not name", args: []string{"hub", "leave", "api-42", "--token-hash", ng.HashToken(ng.NewSecret("another")).String(), "--store", "/data/hub.db"}, known: []ng.HubAgent{worker}, want: []ng.HubAgent{worker}, wantCode: exitOK},
		{name: "leave needs the store", args: []string{"hub", "leave", "api-42", "--token-hash", hash.String()}, known: []ng.HubAgent{worker}, want: []ng.HubAgent{worker}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &hubStore{agents: tt.known}
			var stdout, stderr bytes.Buffer
			app := hubApp(&stdout, &stderr, &agenttest.Docker{}, &agenttest.Hubs{}, agenttest.Hub(), ngtest.KeptGoing())
			app.Hub.Open = store.open

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode || !slices.Equal(store.agents, tt.want) {
				t.Errorf("exit code = %d with agents %+v, want %d with %+v", code, store.agents, tt.wantCode, tt.want)
			}
			if code == exitOK && store.path != "/data/hub.db" {
				t.Errorf("opened the store at %q, want /data/hub.db", store.path)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_HubHand(t *testing.T) {
	worker := ng.HubAgent{Target: "api-42", Role: ng.RoleWorker, TokenHash: ng.HashToken(ng.NewSecret("a token"))}
	lead := ng.HubAgent{Target: "lead", Role: ng.RoleOrchestrator, TokenHash: ng.HashToken(ng.NewSecret("another"))}
	hash, leadHash := worker.TokenHash.String(), lead.TokenHash.String()
	tests := []struct {
		name     string
		args     []string
		known    []ng.HubAgent
		want     ng.Handover
		wantCode int
	}{
		{name: "workers lists whose each worker is as JSON", args: []string{"workers"}, wantCode: exitOK},
		{name: "hand gives the worker to an orchestrator", args: []string{"hand", "api-42", "--token-hash", hash, "--from", "other", "--to", "lead", "--to-token-hash", leadHash}, known: []ng.HubAgent{worker}, want: ng.Handover{Worker: worker, From: "other", To: lead}, wantCode: exitOK},
		{name: "hand takes the worker back and says when it moved meanwhile", args: []string{"hand", "api-42", "--token-hash", hash, "--from", "lead"}, want: ng.Handover{Worker: worker, From: "lead"}, wantCode: exitOK},
		{name: "hand needs the hash of each", args: []string{"hand", "api-42", "--token-hash", hash, "--to", "lead"}, wantCode: exitError},
		{name: "hand refuses a name no agent may have", args: []string{"hand", "api-42", "--token-hash", hash, "--from", "../x"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &hubStore{agents: tt.known, workers: []ng.HubWorker{{HubAgent: worker, Orchestrator: "lead"}}}
			var stdout, stderr bytes.Buffer
			app := hubApp(&stdout, &stderr, &agenttest.Docker{}, &agenttest.Hubs{}, agenttest.Hub(), ngtest.KeptGoing())
			app.Hub.Open = store.open

			code := app.Run(t.Context(), slices.Concat([]string{"hub"}, tt.args, []string{"--store", "/data/hub.db"}))

			if code != tt.wantCode || store.over != tt.want {
				t.Errorf("exit code = %d, moving %+v, want %d and %+v", code, store.over, tt.wantCode, tt.want)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_HubMessages(t *testing.T) {
	waiting := ng.PendingMessages{Target: "api-42", Newest: 7}
	late := ng.UnclosedMessage{ID: 5, Kind: ng.MessageQuestion, From: "lead", To: "api-42", SentAt: time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC), Read: true}
	tests := []struct {
		name     string
		args     []string
		pending  []ng.PendingMessages
		unclosed []ng.UnclosedMessage
		request  ng.HubRequest
		workers  []ng.HubWorker
		want     []ng.PendingMessages
		wantOpen []ng.UnclosedMessage
		wantCode int
	}{
		{name: "watch prints who waits and each open request on one line, and ends with its input", args: []string{"hub", "watch", "--store", "/data/hub.db"}, request: agenttest.Asked(ng.RequestStop), pending: []ng.PendingMessages{waiting}, unclosed: []ng.UnclosedMessage{late}, want: []ng.PendingMessages{waiting}, wantOpen: []ng.UnclosedMessage{late}, wantCode: exitOK},
		{name: "watch prints whose each worker is", args: []string{"hub", "watch", "--store", "/data/hub.db"}, workers: []ng.HubWorker{{HubAgent: ng.HubAgent{Target: "api-42", Role: ng.RoleWorker, TokenHash: ng.HashToken(ng.NewSecret("a token"))}, Orchestrator: "lead"}}, wantCode: exitOK},
		{name: "watch of nothing prints empty lists", args: []string{"hub", "watch", "--store", "/data/hub.db"}, wantCode: exitOK},
		{name: "watch needs the store", args: []string{"hub", "watch"}, wantCode: exitError},
		{name: "woken records it", args: []string{"hub", "woken", "api-42", "--through", "7", "--store", "/data/hub.db"}, pending: []ng.PendingMessages{waiting}, wantCode: exitOK},
		{name: "woken records a second wake alone", args: []string{"hub", "woken", "api-42", "--chased", "5", "--store", "/data/hub.db"}, pending: []ng.PendingMessages{waiting}, unclosed: []ng.UnclosedMessage{late}, want: []ng.PendingMessages{waiting}, wantCode: exitOK},
		{name: "woken needs a message", args: []string{"hub", "woken", "api-42", "--store", "/data/hub.db"}, pending: []ng.PendingMessages{waiting}, want: []ng.PendingMessages{waiting}, wantCode: exitError},
		{name: "woken refuses a name no agent may have", args: []string{"hub", "woken", "../api", "--through", "7", "--store", "/data/hub.db"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &hubStore{pending: tt.pending, unclosed: tt.unclosed, request: tt.request, workers: tt.workers}
			var stdout, stderr bytes.Buffer
			app := hubApp(&stdout, &stderr, &agenttest.Docker{}, &agenttest.Hubs{}, agenttest.Hub(), ngtest.KeptGoing())
			app.Hub.Open = store.open

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode || !slices.Equal(store.pending, tt.want) || !slices.Equal(store.unclosed, tt.wantOpen) {
				t.Errorf("exit code = %d with %+v pending and %+v unclosed, want %d with %+v and %+v", code, store.pending, store.unclosed, tt.wantCode, tt.want, tt.wantOpen)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestHubReport_KeepsTheReportItIsGivenAndRefusesAnyOther(t *testing.T) {
	tests := []struct {
		name  string
		id    string
		input string
		want  string
	}{
		{name: "a report", id: "5", input: "It was not answered.", want: "It was not answered."},
		{name: "no text", id: "5"},
		{name: "text longer than the hub keeps", id: "5", input: strings.Repeat("a", ng.MostHubText+1)},
		{name: "no message's ID", id: "0", input: "It was not answered."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &hubStore{}
			cmd := newHubReportCommand(store.open, func() time.Time { return time.Unix(1, 0) })
			cmd.SetIn(strings.NewReader(tt.input))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{tt.id, "--store", "/data/hub.db"})

			err := cmd.ExecuteContext(t.Context())

			if (err == nil) != (tt.want != "") || store.reported != tt.want {
				t.Errorf("it returned %v and kept %q, want %q", err, store.reported, tt.want)
			}
		})
	}
}
