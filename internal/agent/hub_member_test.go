package agent

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestStart_AHubThatIsDownGivesAWarningAndARunningAgentThatJoinsOnceItIsBack(t *testing.T) {
	w := newWorld()
	w.hubs = &agenttest.Hubs{BuildErr: errors.New("no space left on device")}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || !result.Running {
		t.Fatalf("Run() = %+v, %v, want the agent running", result, err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Severity == ng.SeverityWarning && d.Summary == "ng could not make sure the hub knows worker scratch, so it may not reach the hub yet" &&
			d.Fix == "ng hub status to see why, then ng stop scratch, then ng start worker scratch"
	}) || len(w.docker.HubKnows) > 0 {
		t.Errorf("diagnostics = %+v, hub knows %v; want a warning that the agent is not known yet", result.Diagnostics, w.docker.HubKnows)
	}

	w.hubs.BuildErr = nil
	again, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	want := []ng.HubAgent{{Target: "scratch", Role: ng.RoleWorker, TokenHash: ng.HashToken(ng.NewSecret(agenttest.HubToken))}}
	if err != nil || again.Failed() || !slices.Equal(w.docker.HubKnows, want) {
		t.Fatalf("second Run() = %+v, %v with the hub knowing %v; want it to know %v", again, err, w.docker.HubKnows, want)
	}
	if !slices.ContainsFunc(again.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Severity == ng.SeverityWarning && d.Summary == "The harness of worker scratch may have started without the hub's tools" &&
			d.Fix == "ng stop scratch, then ng start worker scratch"
	}) {
		t.Errorf("second diagnostics = %+v, want a warning that the running harness may lack the tools", again.Diagnostics)
	}
	w.docker.Calls = nil
	third, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || slices.Contains(third.Actions, ng.SyncHub) || len(w.docker.Calls) > 1 {
		t.Errorf("third Run() = %+v, %v with calls %q; want only the login checked", third, err, w.docker.Calls)
	}
}

func TestStart_WarnsOfAnotherRunningAgentItMakesKnownToTheHub(t *testing.T) {
	w := newWorld()
	other := agenttest.Joined(ng.Agent{Target: "other", Kind: "worker", Harness: "fake", Model: "small"})
	w.docker.Listed = []ng.AgentContainer{{Name: other.Container(), Labels: other.Labels(), State: ng.ContainerRunning}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Fix != "ng stop other, then ng start worker other" {
		t.Errorf("Run() = %+v, %v, want only a warning that other may lack the hub's tools", result.Diagnostics, err)
	}
}

func TestStart_WarnsOfAnAgentItMadeKnownWhenTheHubRefusesTheNext(t *testing.T) {
	w := newWorld()
	for _, target := range []string{"first", "second"} {
		agent := agenttest.Joined(ng.Agent{Target: target, Kind: "worker", Harness: "fake", Model: "small"})
		w.docker.Listed = append(w.docker.Listed, ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: ng.ContainerRunning})
	}
	start := w.start()
	start.Hubs.Members = refusing{Docker: w.docker, target: "second"}

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Fix == "ng stop first, then ng start worker first"
	}) {
		t.Errorf("Run() = %+v, %v, want a warning that first may lack the hub's tools", result.Diagnostics, err)
	}
}

// refusing is a hub that cannot be told of the agent on target.
type refusing struct {
	*agenttest.Docker
	target string
}

func (r refusing) JoinHub(ctx context.Context, hub ng.Hub, agent ng.HubAgent) error {
	if agent.Target == r.target {
		return errors.New("exec failed")
	}
	return r.Docker.JoinHub(ctx, hub, agent) //nolint:wrapcheck // the fake it stands in for
}

func TestStart_GivesTheAgentItsOwnTokenAndTheHubItsHashAndRole(t *testing.T) {
	w := newWorld()
	w.kinds[ng.OrchestratorKind] = agenttest.Kind{Prompt: "You orchestrate.\n"}

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "lead", Kind: ng.OrchestratorKind}})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	hash := ng.HashToken(ng.NewSecret(agenttest.HubToken))
	spec := w.docker.Spec
	if spec.HubToken.Reveal() != agenttest.HubToken || spec.Agent.HubToken != hash || spec.Agent.Hub != agenttest.Hub().Container {
		t.Errorf("spec = %+v, want the token, its hash on the agent and this ng's hub", spec)
	}
	if spec.Network != agenttest.Hub().Network || spec.Hub.String() != "172.18.0.2:7878" {
		t.Errorf("spec network = %s at %s, want %s at 172.18.0.2:7878", spec.Network, spec.Hub, agenttest.Hub().Network)
	}
	want := []ng.HubAgent{{Target: "lead", Role: ng.RoleOrchestrator, TokenHash: hash}}
	if !slices.Equal(w.docker.HubKnows, want) {
		t.Errorf("hub knows %v, want %v", w.docker.HubKnows, want)
	}
}

func TestStart_RevokesTheTokenOfAnAgentWhoseContainerIsGone(t *testing.T) {
	w := newWorld()
	gone := ng.HubAgent{Target: "gone", Role: ng.RoleWorker, TokenHash: ng.HashToken(ng.NewSecret("a token"))}
	w.docker.HubKnows = []ng.HubAgent{gone}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || slices.Contains(w.docker.HubKnows, gone) {
		t.Errorf("Run() = %+v, %v with the hub knowing %v; want gone revoked", result, err, w.docker.HubKnows)
	}
}

func TestStart_WarnsWhenTheHubCannotBeAskedWhichAgentsItKnows(t *testing.T) {
	w := newWorld()
	w.docker = ready()
	w.docker.HubErr = errors.New("exec failed")

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || !result.Running || slices.Contains(result.Actions, ng.SyncHub) {
		t.Fatalf("Run() = %+v, %v, want the agent running and the hub left as it is", result, err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Severity == ng.SeverityWarning && d.Summary == "ng could not read which agents the hub knows" && d.Detail == "exec failed"
	}) {
		t.Errorf("diagnostics = %+v, want a warning the hub could not be read", result.Diagnostics)
	}
}

func TestRemove_RevokesTheAgentsTokenAndASecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()
	w.docker.HubKnows = []ng.HubAgent{{Target: "scratch", Role: ng.RoleWorker, TokenHash: agenttest.Scratch().HubToken}}

	first, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if err != nil || first.Failed() || len(w.docker.HubKnows) > 0 {
		t.Fatalf("Run() = %+v, %v with the hub knowing %v; want the token revoked", first, err, w.docker.HubKnows)
	}
	w.docker.Calls = nil
	second, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if err != nil || len(second.Diagnostics) > 0 || len(w.docker.Calls) > 0 {
		t.Errorf("second Run() = %+v, %v with calls %q; want nothing done", second, err, w.docker.Calls)
	}
}

func TestRemove_WarnsWhenTheHubIsDownAndTheNextStartRevokesTheToken(t *testing.T) {
	w := newWorld()
	w.docker = ready()
	w.hubs = &agenttest.Hubs{}
	token := ng.HubAgent{Target: "scratch", Role: ng.RoleWorker, TokenHash: agenttest.Scratch().HubToken}
	w.docker.HubKnows = []ng.HubAgent{token}

	result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if err != nil || result.Failed() || !slices.Contains(result.Actions, ng.RemoveContainer) {
		t.Fatalf("Run() = %+v, %v, want the agent removed", result, err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Severity == ng.SeverityWarning && d.Summary == "The hub has not revoked the token of worker scratch yet"
	}) {
		t.Errorf("diagnostics = %+v, want a warning the token is not revoked yet", result.Diagnostics)
	}

	*w.hubs = *agenttest.HubUp(agenttest.Hub())
	if _, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "other", Kind: "worker"}}); err != nil || slices.Contains(w.docker.HubKnows, token) {
		t.Errorf("the next start = %v, with the hub knowing %v; want the token revoked", err, w.docker.HubKnows)
	}
}

func TestStart_MakesARunningAgentTheHubForgotKnownAgain(t *testing.T) {
	w := newWorld()
	w.docker = ready()
	w.docker.HubKnows = nil

	first, firstErr := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})
	second, secondErr := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if firstErr != nil || !slices.Contains(first.Actions, ng.SyncHub) || !slices.Equal(w.docker.HubKnows, agenttest.KnownTo(agenttest.Scratch())) {
		t.Errorf("first Run() = %+v, %v with the hub knowing %v; want scratch made known", first, firstErr, w.docker.HubKnows)
	}
	if secondErr != nil || slices.Contains(second.Actions, ng.SyncHub) {
		t.Errorf("second Run() = %+v, %v, want no sync", second, secondErr)
	}
}

func TestStart_ANewAgentTheHubCannotBeToldOfIsWarnedOf(t *testing.T) {
	w := newWorld()
	w.docker.HubErr = errors.New("exec failed")

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || !result.Running {
		t.Fatalf("Run() = %+v, %v, want the agent running", result, err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Summary == "ng could not make sure the hub knows worker scratch, so it may not reach the hub yet"
	}) {
		t.Errorf("diagnostics = %+v, want a warning the agent is not known to the hub", result.Diagnostics)
	}
}

func TestStart_MakesTheHubsNetworkAgainWhenAStopRemovedItSinceTheSnapshot(t *testing.T) {
	w := newWorld()
	start := w.start()
	start.Hubs.Networks = &goneAfterSnapshot{Docker: w.docker}

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || !slices.Contains(w.docker.Calls, "create-network ng-hub-network") || w.docker.Spec.Network != "ng-hub-network" {
		t.Errorf("Run() = %+v, %v after %q, want the network made again and the agent on it", result, err, w.docker.Calls)
	}
}

// goneAfterSnapshot is a network a build's ng hub stop removes once a start has looked at it.
type goneAfterSnapshot struct {
	*agenttest.Docker
	looked bool
}

func (g *goneAfterSnapshot) HubNetworkExists(ctx context.Context, hub ng.Hub) (bool, error) {
	if !g.looked {
		g.looked = true
		return true, nil
	}
	return g.Docker.HubNetworkExists(ctx, hub) //nolint:wrapcheck // it stands for the adapter, which says what it was doing
}

type hubHarness struct{ ngtest.Harness }

const onHub = ".fake/hub"

func (h hubHarness) Launch(input ng.LaunchInput) ng.Launch {
	launch := h.Harness.Launch(input)
	if input.HasHubToken {
		launch.Files = append(launch.Files, ng.AgentFile{Path: onHub})
	}
	return launch
}

func TestStart_AHarnessStartedAfreshIsToldOfTheHubOnlyWhenItsAgentHoldsAToken(t *testing.T) {
	before := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"}
	otherHubs := agenttest.Scratch()
	otherHubs.Hub = "ng-hub-0123456789abcdef"
	tests := []struct {
		name string
		// made is the agent whose harness never came up, and nil for a new one.
		made *ng.Agent
		want bool
	}{
		{name: "a new agent", want: true},
		{name: "an agent of this ng's hub", made: new(agenttest.Scratch()), want: true},
		{name: "an agent of another ng's hub", made: &otherHubs, want: true},
		{name: "an agent made before ng had a hub", made: &before},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if tt.made != nil {
				w.docker.Container, w.docker.Labels = ng.ContainerRunning, tt.made.Labels()
			}
			start := w.start()
			start.Harnesses = []ng.Harness{hubHarness{}}

			result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

			if err != nil || result.Failed() || len(w.docker.Files) == 0 {
				t.Fatalf("Run() = %+v, %v with files %v, want the harness started afresh", result, err, w.docker.Files)
			}
			if got := slices.ContainsFunc(w.docker.Files, func(f ng.AgentFile) bool { return f.Path == onHub }); got != tt.want {
				t.Errorf("the harness was told of the hub: %t, want %t", got, tt.want)
			}
		})
	}
}
