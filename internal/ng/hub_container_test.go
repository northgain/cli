package ng

import (
	"slices"
	"strings"
	"testing"
)

func hubImage() Image {
	return Image{Files: map[string]ImageFile{Dockerfile: {Text: "FROM scratch\n"}}}
}

func TestHubFor_AReleaseSharesOneHubAndABuildHasItsOwn(t *testing.T) {
	hash := hubImage().Hash()
	tests := []struct {
		name       string
		running    string
		container  string
		volume     string
		repository string
		line       HubLine
	}{
		{name: "a release", running: "v1.2.3", container: "ng-hub", volume: "ng-hub-store", repository: "ng-hub", line: ReleaseHub},
		{name: "go run", running: "(devel)", container: "ng-hub-" + hash, volume: "ng-hub-store-" + hash, repository: "ng-hub-build", line: BuildHub},
		{name: "go build in a checkout", running: "v0.0.2-0.20261231120000-abcdef123456+dirty", container: "ng-hub-" + hash, volume: "ng-hub-store-" + hash, repository: "ng-hub-build", line: BuildHub},
		{name: "a build with no version", running: "unknown", container: "ng-hub-" + hash, volume: "ng-hub-store-" + hash, repository: "ng-hub-build", line: BuildHub},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hub := HubFor(tt.running, hubImage())

			if hub.Container != tt.container || hub.Volume != tt.volume || hub.Image.Repository != tt.repository || hub.Line != tt.line {
				t.Errorf("HubFor(%q) = %s, %s, %s, %s; want %s, %s, %s, %s",
					tt.running, hub.Container, hub.Volume, hub.Image.Repository, hub.Line, tt.container, tt.volume, tt.repository, tt.line)
			}
		})
	}
}

func TestIsAgentTarget_RefusesTheNamesOfHubs(t *testing.T) {
	for _, target := range []string{"hub", "hub-0123456789abcdef"} {
		if IsAgentTarget(target) {
			t.Errorf("IsAgentTarget(%q) = true, want false: its container would be named as a hub's", target)
		}
	}
	for _, target := range []string{"hubble", "hub-notes", "hub-0123456789abcde"} {
		if !IsAgentTarget(target) {
			t.Errorf("IsAgentTarget(%q) = false, want true: no hub is named so", target)
		}
	}
}

func releaseHub() Hub {
	return HubFor("v1.2.3", hubImage())
}

func hubContainer(hub Hub, state ContainerState, health ContainerHealth) HubContainer {
	return HubContainer{State: state, Image: hub.Image.Tag(), Health: health, Version: hub.Version}
}

func TestPlanHub(t *testing.T) {
	hub := releaseHub()
	old := HubContainer{State: ContainerRunning, Image: "ng-hub:0000000000000000", Health: HealthHealthy, Version: "v1.2.2"}
	newer := HubContainer{State: ContainerRunning, Image: "ng-hub:1111111111111111", Health: HealthHealthy, Version: "v1.3.0"}
	tests := []struct {
		name    string
		found   HubSnapshot
		want    []HubAction
		refused Reason
	}{
		{
			name: "no hub builds it and makes it",
			want: []HubAction{BuildHubImage, CreateHubVolume, CreateHubContainer, StartHubContainer},
		},
		{
			name:  "no hub with its image and store only makes it",
			found: HubSnapshot{Image: true, Volume: true},
			want:  []HubAction{CreateHubContainer, StartHubContainer},
		},
		{
			name:  "a stopped hub is started",
			found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, ContainerStopped, HealthNone)},
			want:  []HubAction{StartHubContainer},
		},
		{
			name:  "another ng's hub is made again, keeping its store",
			found: HubSnapshot{Volume: true, Container: old},
			want:  []HubAction{BuildHubImage, RemoveHubContainer, CreateHubContainer, StartHubContainer},
		},
		{
			name:    "a newer ng's hub is left as it is",
			found:   HubSnapshot{Volume: true, Container: newer},
			refused: ReasonOutdated,
		},
		{
			name:  "a good hub needs nothing",
			found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, ContainerRunning, HealthHealthy)},
		},
		{
			name:  "a hub still starting needs nothing",
			found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, ContainerRunning, HealthStarting)},
		},
		{
			name:    "a hub Docker keeps restarting is left, saying to read its log",
			found:   HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, ContainerRestarting, HealthNone)},
			refused: ReasonNotRunning,
		},
		{
			name:    "a hub that runs and does not answer is left, saying to read its log",
			found:   HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, ContainerRunning, HealthUnhealthy)},
			refused: ReasonNotRunning,
		},
		{
			name:    "a paused hub is refused",
			found:   HubSnapshot{Image: true, Volume: true, Container: hubContainer(hub, "paused", HealthNone)},
			refused: ReasonUnusable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PlanHub(hub, tt.found)

			if !slices.Equal(got, tt.want) {
				t.Errorf("actions = %q, want %q", got, tt.want)
			}
			switch {
			case tt.refused == "" && refused != nil:
				t.Errorf("refused = %+v, want nothing refused", refused)
			case tt.refused != "" && (refused == nil || refused.Reason != tt.refused || refused.Fix == ""):
				t.Errorf("refused = %+v, want reason %s with a fix", refused, tt.refused)
			}
		})
	}
}

func TestPlanHub_AnOlderReleasesHubIsMadeAgainByABuild(t *testing.T) {
	hub := HubFor("(devel)", hubImage())
	found := HubSnapshot{Image: true, Volume: true, Container: HubContainer{State: ContainerRunning, Image: "ng-hub-build:0000000000000000", Version: "(devel)"}}

	got, refused := PlanHub(hub, found)

	want := []HubAction{RemoveHubContainer, CreateHubContainer, StartHubContainer}
	if !slices.Equal(got, want) || refused != nil {
		t.Errorf("PlanHub = %q, %+v; want %q", got, refused, want)
	}
}

func TestPlanHubStop(t *testing.T) {
	release := releaseHub()
	build := HubFor("(devel)", hubImage())
	tests := []struct {
		name  string
		hub   Hub
		found HubSnapshot
		want  []HubAction
	}{
		{name: "a running release hub is stopped, keeping all", hub: release, found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(release, ContainerRunning, HealthHealthy)}, want: []HubAction{StopHubContainer}},
		{name: "a restarting release hub is stopped", hub: release, found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(release, ContainerRestarting, HealthNone)}, want: []HubAction{StopHubContainer}},
		{name: "a stopped release hub needs nothing", hub: release, found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(release, ContainerStopped, HealthNone)}},
		{name: "no release hub needs nothing", hub: release, found: HubSnapshot{Image: true, Volume: true}},
		{name: "a build's hub is removed with its store and image", hub: build, found: HubSnapshot{Image: true, Volume: true, Container: hubContainer(build, ContainerRunning, HealthHealthy)}, want: []HubAction{RemoveHubContainer, RemoveHubVolume, RemoveHubImage}},
		{name: "what is left of a build's hub is removed", hub: build, found: HubSnapshot{Volume: true}, want: []HubAction{RemoveHubVolume}},
		{name: "a build with no hub needs nothing", hub: build},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PlanHubStop(tt.hub, tt.found)

			if !slices.Equal(got, tt.want) {
				t.Errorf("actions = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHub_Found(t *testing.T) {
	hub := releaseHub()
	labels := hub.Labels()
	agent := Agent{Target: "42", Kind: "worker", Harness: "some-harness", OnTicket: true}
	tests := []struct {
		name       string
		containers []AgentContainer
		want       ContainerState
	}{
		{name: "its container", containers: []AgentContainer{{Name: "ng-hub", Labels: labels, State: ContainerRunning, Image: hub.Image.Tag(), Health: HealthHealthy}}, want: ContainerRunning},
		{name: "none", containers: []AgentContainer{{Name: agent.Container(), Labels: agent.Labels(), State: ContainerRunning}}, want: ContainerMissing},
		{name: "another build's hub", containers: []AgentContainer{{Name: "ng-hub-0123456789abcdef", Labels: map[string]string{"ng": "1", "ng.hub": "ng-hub-0123456789abcdef"}, State: ContainerRunning}}, want: ContainerMissing},
		{name: "a container named as the hub that ng did not label so", containers: []AgentContainer{{Name: "ng-hub", Labels: map[string]string{"ng": "1"}, State: ContainerRunning}}, want: ContainerMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hub.Found(tt.containers)

			if got.State != tt.want {
				t.Errorf("Found = %+v, want state %q", got, tt.want)
			}
		})
	}
}

func TestAgentContainer_ListedIsNeverAHub(t *testing.T) {
	for _, hub := range []Hub{releaseHub(), HubFor("(devel)", hubImage())} {
		container := AgentContainer{Name: hub.Container, Labels: hub.Labels(), State: ContainerRunning}

		if listed, found := container.Listed(); found {
			t.Errorf("%s listed as the agent %+v, want no agent", hub.Container, listed)
		}
	}
}

func TestHub_Report(t *testing.T) {
	hub := releaseHub()
	tests := []struct {
		name    string
		found   HubContainer
		state   HubState
		problem Severity
	}{
		{name: "missing", state: HubMissing, problem: SeverityWarning},
		{name: "stopped", found: hubContainer(hub, ContainerStopped, HealthNone), state: HubStopped, problem: SeverityWarning},
		{name: "starting", found: hubContainer(hub, ContainerRunning, HealthStarting), state: HubStarting, problem: SeverityWarning},
		{name: "restarting", found: hubContainer(hub, ContainerRestarting, HealthNone), state: HubRestarting, problem: SeverityWarning},
		{name: "another ng's version", found: HubContainer{State: ContainerRunning, Image: "ng-hub:0000000000000000", Health: HealthHealthy, Version: "v1.2.2"}, state: HubOtherVersion, problem: SeverityWarning},
		{name: "answers", found: hubContainer(hub, ContainerRunning, HealthHealthy), state: HubAnswering},
		{name: "does not answer", found: hubContainer(hub, ContainerRunning, HealthUnhealthy), state: HubNotAnswering, problem: SeverityError},
		{name: "a state ng does not change", found: hubContainer(hub, "paused", HealthNone), state: HubUnusable, problem: SeverityError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hub.Report(tt.found)

			if got.State != tt.state {
				t.Errorf("state = %q, want %q", got.State, tt.state)
			}
			if got.Words() == "" || !strings.Contains(got.Words(), hub.Container) {
				t.Errorf("Words() = %q, want it to name %s", got.Words(), hub.Container)
			}
			switch {
			case tt.problem == "" && got.Problem != nil:
				t.Errorf("problem = %+v, want none", got.Problem)
			case tt.problem != "" && (got.Problem == nil || got.Problem.Severity != tt.problem || got.Problem.Fix == ""):
				t.Errorf("problem = %+v, want a %s with a fix", got.Problem, tt.problem)
			}
		})
	}
}

func TestHub_OtherBuildHubs(t *testing.T) {
	hub := HubFor("(devel)", hubImage())
	other := "ng-hub-0123456789abcdef"
	containers := []AgentContainer{
		{Name: hub.Container, Labels: hub.Labels(), State: ContainerRunning},
		{Name: "ng-hub", Labels: releaseHub().Labels(), State: ContainerRunning, Image: "ng-hub:2222222222222222"},
		{Name: other, Labels: map[string]string{"ng": "1", "ng.hub": other, "ng.version": "(devel)"}, State: ContainerStopped, Image: "ng-hub-build:0123456789abcdef"},
		{Name: "ng-42", Labels: Agent{Target: "42", Kind: "worker", Harness: "some-harness", OnTicket: true}.Labels(), State: ContainerRunning},
	}

	got := hub.Others(containers)

	if len(got) != 1 || got[0].Container != other {
		t.Fatalf("Others = %+v, want only %s: never this ng's hub, nor the releases' hub", got, other)
	}
	want := []string{
		"docker container rm --force " + other,
		"docker volume rm ng-hub-store-0123456789abcdef",
		"docker image rm ng-hub-build:0123456789abcdef",
	}
	if !slices.Equal(got[0].RemoveCommands, want) {
		t.Errorf("RemoveCommands = %q, want %q", got[0].RemoveCommands, want)
	}
}

func TestHub_Stopped(t *testing.T) {
	release, build := releaseHub(), HubFor("(devel)", hubImage())
	tests := []struct {
		name    string
		hub     Hub
		actions []HubAction
		want    string
	}{
		{name: "a release's hub stopped", hub: release, actions: []HubAction{StopHubContainer}, want: "Stopped the hub ng-hub. Its store ng-hub-store is kept, and the next agent's start starts it again."},
		{name: "a release's hub not running", hub: release, want: "The hub ng-hub is not running."},
		{name: "a build's hub removed", hub: build, actions: []HubAction{RemoveHubContainer, RemoveHubVolume, RemoveHubImage}, want: "Removed this build's hub: its container " + build.Container + ", its store " + build.Volume + " and its image " + build.Image.Tag() + "."},
		{name: "a build's hub whose stop failed after its container", hub: build, actions: []HubAction{RemoveHubContainer}, want: "Removed this build's hub: its container " + build.Container + "."},
		{name: "a build with no hub", hub: build, want: "This build of ng has no hub."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.hub.Stopped(tt.actions); got != tt.want {
				t.Errorf("Stopped() = %q, want %q", got, tt.want)
			}
		})
	}
}
