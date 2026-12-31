package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func hubApp(stdout, stderr *bytes.Buffer, docker *agenttest.Docker, hubs *agenttest.Hubs, hub ng.Hub) App {
	return App{Stdout: stdout, Stderr: stderr, Hub: Hub{
		Status: agent.HubStatus{Hub: hub, Containers: docker},
		Stop:   agent.HubStop{Hubs: agent.Hubs{Hub: hub, Locks: hubs, Images: hubs, Containers: hubs, Store: hubs}},
		Logs:   agent.HubLogs{Hub: hub, Logs: hubs},
		Ping: func(_ context.Context, address string) error {
			if address != defaultHubAddress {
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
	tests := []struct {
		name     string
		args     []string
		hub      ng.Hub
		docker   agenttest.Docker
		hubs     *agenttest.Hubs
		wantCode int
	}{
		{name: "status of a hub that answers", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering}}, wantCode: exitOK},
		{name: "status lists the hubs of other builds", args: []string{"hub", "status"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering, otherHub}}, wantCode: exitOK},
		{name: "status as json", args: []string{"hub", "status", "--json"}, docker: agenttest.Docker{Listed: []ng.AgentContainer{answering, otherHub}}, wantCode: exitOK},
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
			var stdout, stderr bytes.Buffer

			code := hubApp(&stdout, &stderr, &tt.docker, hubs, hub).Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
