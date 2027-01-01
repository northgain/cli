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

func TestStart_BringsUpAHubThatIsDownBeforeTheAgentAndASecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	w.hubs = &agenttest.Hubs{}
	progress := &recorder{}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest(), Progress: progress})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	wantHub := []string{"build ng-hub", "create-volume ng-hub-store", "create ng-hub at 172.18.0.2", "start ng-hub", "remove-older ng-hub"}
	// Making the network, bringing the hub up, making the agent's container on the network and making the agent known each take the hub's lock.
	if !slices.Equal(w.hubs.Calls, wantHub) || w.hubs.Released != 4 {
		t.Errorf("hub calls = %q, released %d times; want %q under the lock, taken four times", w.hubs.Calls, w.hubs.Released, wantHub)
	}
	if !slices.Contains(progress.events, "  #1 building ng-hub") {
		t.Errorf("progress = %q, want the hub's build passed on", progress.events)
	}
	if i, j := slices.Index(result.Actions, ng.EnsureHub), slices.Index(result.Actions, ng.CreateContainer); i < 0 || i > j {
		t.Errorf("actions = %q, want the hub brought up before the agent's container is made", result.Actions)
	}

	w.hubs.Calls = nil
	again, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || slices.Contains(again.Actions, ng.EnsureHub) || len(w.hubs.Calls) > 0 {
		t.Errorf("second Run() = %+v, %v with hub calls %q; want the hub left as it is", again, err, w.hubs.Calls)
	}
}

func TestStart_GoesOnWithAWarningWhenTheHubCannotBeBroughtUp(t *testing.T) {
	w := newWorld()
	w.hubs = &agenttest.Hubs{BuildErr: errors.New("no space left on device")}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || !result.Running {
		t.Fatalf("Run() = %+v, %v, want the agent started", result, err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool {
		return d.Severity == ng.SeverityWarning && d.Summary == "ng could not bring up the hub" && d.Fix == "ng hub logs"
	}) {
		t.Errorf("diagnostics = %+v, want a warning that the hub could not be brought up", result.Diagnostics)
	}
}

func TestStart_LeavesANewerReleasesHubWithAWarning(t *testing.T) {
	w := newWorld()
	w.hubs = &agenttest.Hubs{ImageThere: true, VolumeThere: true, Container: ng.HubContainer{State: ng.ContainerRunning, Image: "ng-hub:1111111111111111", Version: "v9.0.0"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || len(w.hubs.Calls) > 0 {
		t.Fatalf("Run() = %+v, %v with hub calls %q; want the agent started and the hub left", result, err, w.hubs.Calls)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool { return d.Reason == ng.ReasonOutdated && d.Fix == "ng update" }) {
		t.Errorf("diagnostics = %+v, want one that says to update ng", result.Diagnostics)
	}
}

func TestStart_CancelledWhileLookingAtTheHubStops(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w.hubs.FindErr = ctx.Err()

	result, err := w.start().Run(ctx, StartInput{Request: scratchRequest()})

	if !errors.Is(err, context.Canceled) || len(result.Diagnostics) > 0 {
		t.Errorf("Run() = %+v, %v; want it cancelled, blaming nothing on the hub", result.Diagnostics, err)
	}
}

func TestHubStop_SaysOnlyWhatItDidWhenAStepFails(t *testing.T) {
	build := ng.HubFor("(devel)", agenttest.Hub().Image)
	fake := agenttest.HubUp(build)
	fake.RemoveVolumeErr = errors.New("volume is in use")

	result, err := HubStop{Hubs: hubsOn(build, fake)}.Run(t.Context(), HubStopInput{})

	if err == nil || !slices.Equal(result.Actions, []ng.HubAction{ng.RemoveLaunchAgent, ng.RemoveHubContainer}) {
		t.Errorf("Run() = %v, %v; want the error, and only the LaunchAgent's and the container's removals done", result.Actions, err)
	}
}

func hubsOn(hub ng.Hub, fake *agenttest.Hubs) Hubs {
	return Hubs{Hub: hub, Locks: fake, Images: fake, Containers: fake, Store: fake, Networks: &agenttest.Docker{}, Members: &agenttest.Docker{}, LaunchAgents: launchAgentsOn(ngtest.KeptGoing())}
}

func launchAgentsOn(launchd *ngtest.Launchd) LaunchAgents {
	place := ngtest.LaunchAgentPlace()
	return LaunchAgents{Place: place, Own: place.For(ng.BuildHub, "/tmp/ng-1/ng"), Launchd: launchd}
}

func TestHubStop(t *testing.T) {
	release := agenttest.Hub()
	build := ng.HubFor("(devel)", release.Image)
	tests := []struct {
		name string
		hub  ng.Hub
		want []string
		kept bool
	}{
		{name: "a release's hub and LaunchAgent are kept, and the hub stopped", hub: release, want: []string{"stop ng-hub"}, kept: true},
		{name: "a build's hub is removed with its store, image and LaunchAgent", hub: build, want: []string{"remove " + build.Container, "remove-volume " + build.Volume, "remove-image " + build.Image.Tag()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := agenttest.HubUp(tt.hub)
			hubs, launchd := hubsOn(tt.hub, fake), ngtest.KeptGoing()
			hubs.LaunchAgents = launchAgentsOn(launchd)
			stop := HubStop{Hubs: hubs}

			_, err := stop.Run(t.Context(), HubStopInput{})

			if err != nil || !slices.Equal(fake.Calls, tt.want) || fake.Released != 1 {
				t.Fatalf("Run() = %v with calls %q, released %d times; want %q under the lock", err, fake.Calls, fake.Released, tt.want)
			}
			if locked := fake.ReleasedLaunchAgent == 1; locked == tt.kept {
				t.Errorf("the LaunchAgent's lock was taken: %t, want it only for one that is removed", locked)
			}
			if launchd.Found.State.There() != tt.kept {
				t.Errorf("the LaunchAgent is there: %t, want %t", launchd.Found.State.There(), tt.kept)
			}

			fake.Calls = nil
			again, err := stop.Run(t.Context(), HubStopInput{})

			if err != nil || len(again.Actions) > 0 || len(fake.Calls) > 0 {
				t.Errorf("second Run() = %+v, %v with calls %q; want nothing done", again, err, fake.Calls)
			}
		})
	}
}

func TestHubStatus_CancelledWhileItListsLaunchAgentsIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	launchAgents := launchAgentsOn(&ngtest.Launchd{FindErr: context.Canceled})

	_, err := HubStatus{Hub: agenttest.Hub(), Containers: &agenttest.Docker{}, LaunchAgents: launchAgents}.Run(ctx, HubStatusInput{})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want it cancelled", err)
	}
}

func TestHubStatus(t *testing.T) {
	hub := agenttest.Hub()
	other := ng.HubFor("(devel)", ng.Image{Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM other\n"}}})
	answering := ng.AgentContainer{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy}
	tests := []struct {
		name    string
		docker  agenttest.Docker
		state   ng.HubState
		problem ng.Reason
		others  int
	}{
		{name: "Docker is not running", docker: agenttest.Docker{ListErr: errors.New("connection refused")}, state: ng.HubUnknown, problem: ng.ReasonNotRunning},
		{name: "no hub", state: ng.HubMissing, problem: ng.ReasonNotRunning},
		{name: "a hub that answers, beside a build's", docker: agenttest.Docker{Listed: []ng.AgentContainer{answering, {Name: other.Container, Labels: other.Labels(), State: ng.ContainerStopped}}}, state: ng.HubAnswering, others: 1},
	}
	launchAgents := launchAgentsOn(&ngtest.Launchd{})
	other1 := launchAgents.Place.For(ng.BuildHub, "/tmp/ng-2/ng")
	launchAgents.Launchd = &ngtest.Launchd{Others: []ng.InstalledLaunchAgent{{Label: launchAgents.Own.Label}, {Label: other1.Label}}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := HubStatus{Hub: hub, Containers: &tt.docker, LaunchAgents: launchAgents}.Run(t.Context(), HubStatusInput{})

			if err != nil || result.Report.State != tt.state || len(result.Report.Others) != tt.others {
				t.Fatalf("Run() = %+v, %v; want state %q and %d other hubs", result, err, tt.state, tt.others)
			}
			if problem := result.Report.Problem; (problem == nil) != (tt.problem == "") || (problem != nil && problem.Reason != tt.problem) {
				t.Errorf("problem = %+v, want %q", problem, tt.problem)
			}
			if len(result.Report.LaunchAgents) != 1 {
				t.Errorf("LaunchAgents = %+v, want only the other build's", result.Report.LaunchAgents)
			}
		})
	}
}

func TestHubLogs_PassesOnEachLineWithoutWhatActsOnTheTerminal(t *testing.T) {
	fake := agenttest.HubUp(agenttest.Hub())
	fake.Logged = []string{"one", "two\x1b[2J"}
	var lines []string

	_, err := HubLogs{Hub: agenttest.Hub(), Logs: fake}.Run(t.Context(), HubLogsInput{Output: func(line string) { lines = append(lines, line) }})

	if want := []string{"one", "two[2J"}; err != nil || !slices.Equal(lines, want) {
		t.Errorf("Run() = %v passing %q, want %q", err, lines, want)
	}
}

func TestHubLogs_SaysThereIsNoHub(t *testing.T) {
	result, err := HubLogs{Hub: agenttest.Hub(), Logs: &agenttest.Hubs{}}.Run(t.Context(), HubLogsInput{Output: func(string) { t.Error("a line was passed on") }})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Summary != "There is no hub ng-hub" {
		t.Errorf("Run() = %+v, %v; want that there is no hub", result, err)
	}
}

func TestWatch_SaysHowTheHubStandsFromTheSameList(t *testing.T) {
	hub := agenttest.Hub()
	docker := &agenttest.Docker{Listed: []ng.AgentContainer{
		agenttest.Container("scratch", ng.ContainerStopped),
		{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthUnhealthy},
	}}
	w := watchState{Watch: Watch{List: List{Containers: docker, Waking: Waking{Hub: hub}}}, updates: make(chan watchedList, 1)}

	err := w.list(t.Context())

	if update := <-w.updates; err != nil || len(update.agents) != 1 || update.hub.State != ng.HubNotAnswering {
		t.Errorf("list() = %v, showing %+v; want the one agent and the hub not answering", err, update)
	}
}
