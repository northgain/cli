package ng

import (
	"slices"
	"strings"
	"testing"
)

func postgres() Service {
	return Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}}
}

func TestPlanServiceStart(t *testing.T) {
	current := postgres().Labels()
	older := Service{Name: "postgres-18", Image: "postgres:18.1-alpine", Ports: []int{5432}}.Labels()
	image := []string{"/var/lib/postgresql"}
	tests := []struct {
		name        string
		found       ServiceFound
		want        []ServiceAction
		wantVolumes []string
		readImage   bool
		warns       bool
		refused     bool
	}{
		{name: "a missing service first reads its image", found: ServiceFound{Network: true}, readImage: true},
		{
			name:        "a missing service, its image read, is made with a volume at each path",
			found:       ServiceFound{ImageRead: true, Volumes: image},
			want:        []ServiceAction{ServiceCreateNetwork, ServiceCreateVolume, ServiceCreateContainer, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady},
			wantVolumes: image,
		},
		{
			name:  "an image that declares no volume makes none",
			found: ServiceFound{Network: true, ImageRead: true},
			want:  []ServiceAction{ServiceCreateContainer, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady},
		},
		{
			name:  "a stopped, unchanged service is started without reading its image",
			found: ServiceFound{Network: true, Container: ContainerStopped, Labels: current},
			want:  []ServiceAction{ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady},
		},
		{name: "a stopped, changed service reads the new image", found: ServiceFound{Network: true, Container: ContainerStopped, Labels: older}, readImage: true},
		{
			name:        "a stopped, changed service, its image read, is made again",
			found:       ServiceFound{Network: true, Container: ContainerStopped, Labels: older, ImageRead: true, Volumes: []string{"/var/lib/postgresql/18"}},
			want:        []ServiceAction{ServiceRemoveContainer, ServiceCreateVolume, ServiceCreateContainer, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady},
			wantVolumes: []string{"/var/lib/postgresql/18"},
		},
		{name: "a running, unchanged service is only asked whether it is ready", found: ServiceFound{Network: true, Container: ContainerRunning, Labels: current}, want: []ServiceAction{ServiceWaitForReady}},
		{name: "a running, changed service is only asked, and warns", found: ServiceFound{Network: true, Container: ContainerRunning, Labels: older}, want: []ServiceAction{ServiceWaitForReady}, warns: true},
		{name: "a container Docker is restarting is only asked whether it is ready", found: ServiceFound{Network: true, Container: ContainerRestarting, Labels: current}, want: []ServiceAction{ServiceWaitForReady}},
		{name: "a dead container reads the image", found: ServiceFound{Network: true, Container: ContainerDead, Labels: current}, readImage: true},
		{
			name:  "a dead container, its image read, is made again",
			found: ServiceFound{Network: true, Container: ContainerDead, Labels: current, ImageRead: true},
			want:  []ServiceAction{ServiceRemoveContainer, ServiceCreateContainer, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady},
		},
		{name: "a paused container is refused", found: ServiceFound{Network: true, Container: "paused", Labels: current}, refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanServiceStart(postgres(), tt.found)

			if !slices.Equal(plan.Actions, tt.want) || !slices.Equal(plan.Volumes, tt.wantVolumes) {
				t.Errorf("actions %q, volumes %q; want %q, %q", plan.Actions, plan.Volumes, tt.want, tt.wantVolumes)
			}
			if plan.ReadImage != tt.readImage || (len(plan.Warnings) > 0) != tt.warns || (plan.Refused != nil) != tt.refused {
				t.Errorf("read image %t, warnings %v, refused %v", plan.ReadImage, plan.Warnings, plan.Refused)
			}
		})
	}
}

func TestPlanServiceStop(t *testing.T) {
	tests := []struct {
		state ContainerState
		want  []ServiceAction
	}{
		{state: ContainerMissing},
		{state: ContainerStopped},
		{state: ContainerRunning, want: []ServiceAction{ServiceStopContainer}},
		{state: ContainerRestarting, want: []ServiceAction{ServiceStopContainer}},
		{state: "paused", want: []ServiceAction{ServiceStopContainer}},
		{state: ContainerDead},
	}
	for _, tt := range tests {
		t.Run("container "+string(tt.state), func(t *testing.T) {
			if got := PlanServiceStop(ServiceFound{Container: tt.state}); !slices.Equal(got, tt.want) {
				t.Errorf("PlanServiceStop() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestServiceFound_RestartedIsStoppedOnlyWhenTheStopActedOnIt(t *testing.T) {
	if got := (ServiceFound{Container: ContainerDead}).Restarted().Container; got != ContainerDead {
		t.Errorf("dead container restarted = %q, want dead, for the start to make it again", got)
	}
	if got := (ServiceFound{Container: ContainerRestarting}).Restarted().Container; got != ContainerStopped {
		t.Errorf("restarting container restarted = %q, want stopped", got)
	}
	if got := (ServiceFound{}).Restarted().Container; got != ContainerMissing {
		t.Errorf("missing container restarted = %q, want missing", got)
	}
}

func TestPickServiceCopy(t *testing.T) {
	api := ServiceCopy{Where: "apps/api/.ng/services/postgres-18", Service: postgres(), Script: []byte("a")}
	web := api
	web.Where = "apps/web/.ng/services/postgres-18"
	otherScript, otherPorts := web, web
	otherScript.Script = []byte("b")
	otherPorts.Service.Ports = []int{5433}
	tests := []struct {
		name    string
		copies  []ServiceCopy
		refused bool
	}{
		{name: "one copy", copies: []ServiceCopy{api}},
		{name: "identical copies run once", copies: []ServiceCopy{api, web}},
		{name: "a different script is refused", copies: []ServiceCopy{api, otherScript}, refused: true},
		{name: "different ports are refused", copies: []ServiceCopy{api, otherPorts}, refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PickServiceCopy(tt.copies)
			if (refused != nil) != tt.refused {
				t.Fatalf("refused = %v, want refused %t", refused, tt.refused)
			}
			if refused != nil && (!strings.Contains(refused.Detail, api.Where) || !strings.Contains(refused.Detail, web.Where)) {
				t.Errorf("detail %q does not name both copies", refused.Detail)
			}
			if refused == nil && got.Where != api.Where {
				t.Errorf("picked %q, want the first", got.Where)
			}
		})
	}
}

func TestService_VolumeIsNamedByItsPathNotItsPlace(t *testing.T) {
	s := postgres()
	a, b := s.Volume("/var/lib/postgresql"), s.Volume("/data")
	if a == b || !strings.HasPrefix(a, "ng-service-postgres-18-") || len(a) != len("ng-service-postgres-18-")+8 {
		t.Errorf("volumes %q and %q, want two names of ng-service-postgres-18- and 8 hex digits", a, b)
	}
	if a != s.Volume("/var/lib/postgresql") {
		t.Error("one path named two volumes")
	}
}

func TestService_LabelsTieItToNgAndChangeWithItsSettings(t *testing.T) {
	s := postgres()
	labels := s.Labels()
	if labels["ng"] != "1" || labels["ng.service"] != "postgres-18" {
		t.Errorf("labels = %v, want ng=1 and ng.service=postgres-18", labels)
	}
	moved := s
	moved.Ports = []int{5433}
	if moved.Labels()[labelServiceSettings] == labels[labelServiceSettings] {
		t.Error("new ports kept the settings label")
	}
	if got := s.VolumeLabels("/data"); got["ng.service"] != "postgres-18" || got["ng.volume-path"] != "/data" {
		t.Errorf("volume labels = %v", got)
	}
}

func TestService_StopWarningNamesEachUser(t *testing.T) {
	warning := postgres().StopWarning([]Agent{{Target: "api-42"}, {Target: "web-7"}})
	text := strings.Join(warning.Lines, "\n")
	if !strings.Contains(text, "api-42") || !strings.Contains(text, "web-7") || warning.Question != "Stop postgres-18?" {
		t.Errorf("warning = %+v", warning)
	}
}

func TestService_StoppedAndStarted(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{name: "stopped", got: postgres().Stopped(true, []ServiceAction{ServiceStopContainer}), want: "Stopped postgres-18."},
		{name: "already stopped", got: postgres().Stopped(true, nil), want: "postgres-18 is already stopped."},
		{name: "missing", got: postgres().Stopped(false, nil), want: "No service is named postgres-18, so there is nothing to stop."},
		{name: "started", got: postgres().Started([]ServiceAction{ServiceStartContainer, ServiceWaitForReady}), want: "Started postgres-18."},
		{name: "already running, only asked", got: postgres().Started([]ServiceAction{ServiceWaitForReady}), want: "postgres-18 is already running."},
		{name: "restarted", got: postgres().Started([]ServiceAction{ServiceStopContainer, ServiceStartContainer, ServiceWaitForReady}), want: "Restarted postgres-18."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestHeldElsewhere_NamesWhatIsHeld(t *testing.T) {
	held := HeldElsewhere("postgres-18", "service")
	if held.Reason != ReasonAlreadyExists || held.Summary != "Another ng is already changing postgres-18" || held.Detail != "ng changes one service from one place at a time" {
		t.Errorf("HeldElsewhere() = %+v", held)
	}
}

func TestServicePlan_StepsMakeOneStepOfCreatingTheContainer(t *testing.T) {
	plan := ServicePlan{Service: postgres(), Actions: []ServiceAction{
		ServiceStopContainer, ServiceCreateNetwork, ServiceRemoveContainer, ServiceCreateVolume, ServiceCreateContainer, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady,
	}}

	var got []string
	for _, step := range plan.Steps() {
		got = append(got, step.Name)
	}

	want := []string{
		"Stopping ng-service-postgres-18",
		"Creating network ng",
		"Creating ng-service-postgres-18 from postgres:18-alpine",
		"Copying ng-service into ng-service-postgres-18",
		"Starting ng-service-postgres-18",
		"Waiting for postgres-18 to say ready",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Steps() = %q, want %q", got, want)
	}
}

func TestAgentContainer_AServicesContainerIsNeverListedAsAnAgent(t *testing.T) {
	s := postgres()
	container := AgentContainer{Name: s.Container(), Labels: s.Labels(), State: ContainerRunning}

	if listed, ok := container.Listed(); ok {
		t.Errorf("Listed() = %+v, want a service's container left out of ng ls", listed)
	}
}
