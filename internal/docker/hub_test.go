package docker

import (
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func testHub() ng.Hub {
	return ng.HubFor("v1.2.3", ng.Image{Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM scratch\n"}}})
}

func TestCreateHub_OpensNothingOfTheMacAndHoldsNoLogin(t *testing.T) {
	runner := &commandtest.Runner{}
	hub := testHub()

	if err := New(runner).CreateHub(t.Context(), hub); err != nil {
		t.Fatalf("CreateHub: %v", err)
	}

	want := []string{
		"docker", "container", "create", "--name", "ng-hub", "--pull", "never", "--security-opt", "no-new-privileges", "--network", "ng",
		"--init", "--cap-drop", "ALL", "--memory", ng.HubMemory, "--pids-limit", "256",
		"--read-only", "--tmpfs", "/tmp:size=64m", "--restart", "unless-stopped",
		"--mount", "type=volume,source=ng-hub-store,target=/data",
		"--label", "ng=1", "--label", "ng.hub=ng-hub", "--label", "ng.version=v1.2.3",
		hub.Image.Tag(),
	}
	if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q,\nwant %q", got, want)
	}
}

func TestFindHub_ReadsItsImageHealthAndVersion(t *testing.T) {
	hub := testHub()
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		if call.Args[1] == "inspect" {
			return command.Result{Stdout: `{"Name":"/ng-hub","State":{"Status":"running","Health":{"Status":"healthy"}},"Config":{"Image":"` + hub.Image.Tag() + `","Labels":{"ng":"1","ng.hub":"ng-hub","ng.version":"v1.2.3"}}}` + "\n"}, nil
		}
		return command.Result{Stdout: `{"ID":"c1"}` + "\n"}, nil
	}}

	got, err := New(runner).FindHub(t.Context(), hub)

	want := ng.HubContainer{State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy, Version: "v1.2.3"}
	if err != nil || got != want {
		t.Errorf("FindHub() = %+v, %v; want %+v", got, err, want)
	}
	if ls := strings.Join(runner.Calls[0].Command(), " "); !strings.Contains(ls, "--filter name=^ng-hub$ --filter label=ng=1 --filter label=ng.hub=ng-hub") {
		t.Errorf("listed with %q, want the hub's name and labels", ls)
	}
}

func TestCreateVolume_LabelsItAsTheHubs(t *testing.T) {
	runner := &commandtest.Runner{}

	if err := New(runner).CreateVolume(t.Context(), testHub()); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}

	want := []string{"docker", "volume", "create", "--label", "ng=1", "--label", "ng.hub=ng-hub", "--label", "ng.version=v1.2.3", "ng-hub-store"}
	if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestRemoveVolume_RemovesOnlyAVolumeNgMadeForTheHub(t *testing.T) {
	tests := []struct {
		name   string
		listed string
		want   [][]string
	}{
		{
			name:   "the hub's volume",
			listed: `{"Name":"ng-hub-store"}` + "\n",
			want: [][]string{
				{"docker", "volume", "ls", "--filter", "name=ng-hub-store", "--filter", "label=ng=1", "--filter", "label=ng.hub=ng-hub", "--format", "{{json .}}"},
				{"docker", "volume", "rm", "ng-hub-store"},
			},
		},
		{
			name: "no volume of the hub's",
			want: [][]string{{"docker", "volume", "ls", "--filter", "name=ng-hub-store", "--filter", "label=ng=1", "--filter", "label=ng.hub=ng-hub", "--format", "{{json .}}"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.listed}, nil)}

			if err := New(runner).RemoveVolume(t.Context(), testHub()); err != nil {
				t.Fatalf("RemoveVolume: %v", err)
			}

			if !slices.EqualFunc(runner.Commands(), tt.want, slices.Equal) {
				t.Errorf("ran %q, want %q", runner.Commands(), tt.want)
			}
		})
	}
}

func TestHubLogs_FollowsOnlyWhenAsked(t *testing.T) {
	for _, follow := range []bool{false, true} {
		runner := &commandtest.Runner{Lines: []string{"Serving the hub on [::]:7878. Stop it with Ctrl-C."}}
		var lines []string

		err := New(runner).HubLogs(t.Context(), ng.HubFor("v1.2.3", ng.Image{}), follow, func(line string) { lines = append(lines, line) })

		want := []string{"docker", "container", "logs", "ng-hub"}
		if follow {
			want = []string{"docker", "container", "logs", "--follow", "ng-hub"}
		}
		if err != nil || !slices.Equal(runner.Calls[0].Command(), want) || len(lines) != 1 {
			t.Errorf("HubLogs(follow %t) = %v, ran %q passing %q; want %q passing its one line", follow, err, runner.Calls[0].Command(), lines, want)
		}
	}
}
