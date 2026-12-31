package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
	"github.com/northgain/cli/internal/service/servicetest"
)

func serviceApp(docker *servicetest.Docker, fake servicetest.Checkout) ServiceCommands {
	locks := &servicetest.Locks{}
	services := service.Services{Locks: locks, Docker: docker, Containers: docker, Inside: docker, Users: docker, Poll: time.Millisecond}
	checkout := service.Checkout{Tree: fake, Settings: fake, Git: fake}
	return ServiceCommands{
		Dir:     servicetest.Dir,
		Start:   service.Start{Checkout: checkout, Services: services},
		Stop:    service.Stop{Checkout: checkout, Services: services},
		Restart: service.Restart{Checkout: checkout, Services: services},
	}
}

func TestRun_Service(t *testing.T) {
	missing := func() *servicetest.Docker { return &servicetest.Docker{Declared: []string{"/var/lib/postgresql"}} }
	running := func() *servicetest.Docker { return servicetest.Running(servicetest.Postgres().Service) }
	used := func() *servicetest.Docker {
		d := running()
		d.Users = []ng.AgentContainer{servicetest.User("api-42")}
		return d
	}
	differing := servicetest.Postgres()
	differing.Where, differing.Script = "./apps/web/.ng/services/postgres-18", []byte("#!/bin/sh\nexit 1\n")
	below := servicetest.Postgres()
	below.Where = "mono/.ng/services/postgres-18"
	outside := servicetest.Checkout{Outside: true, Copies: []ng.ServiceCopy{below}, Origins: map[string]string{servicetest.Dir + "/mono": servicetest.Monorepo().URL}}
	unplaced := outside
	unplaced.GitErr = map[string]error{servicetest.Dir + "/mono": errors.New("detected dubious ownership")}
	besideUnplaced := unplaced
	besideUnplaced.Outside = false
	tests := []struct {
		name   string
		args   []string
		docker *servicetest.Docker
		// checkout is monorepo's clone holding Postgres when it holds no copy.
		checkout servicetest.Checkout
		wantCode int
	}{
		{name: "start makes a missing service and waits for it", args: []string{"service", "start", "postgres-18"}, docker: missing(), wantCode: exitOK},
		{name: "start as JSON prints the steps to stderr", args: []string{"service", "start", "postgres-18", "--json"}, docker: missing(), wantCode: exitOK},
		{name: "start on a running service only asks whether it is ready", args: []string{"service", "start", "postgres-18"}, docker: running(), wantCode: exitOK},
		{name: "start refuses copies that differ", args: []string{"service", "start", "postgres-18"}, docker: missing(),
			checkout: servicetest.Checkout{Copies: []ng.ServiceCopy{servicetest.Postgres(), differing}}, wantCode: exitError},
		{name: "start of a service no folder defines is misuse", args: []string{"service", "start", "redis-8"}, docker: missing(), wantCode: exitError},
		{name: "start of a service that never gets ready", args: []string{"service", "start", "postgres-18"},
			docker: &servicetest.Docker{Network: true, NotReady: 1 << 30, States: []ng.ContainerState{ng.ContainerStopped}}, wantCode: exitError},
		{name: "start in a repo other than the one named refuses", args: []string{"service", "start", "postgres-18", "--repo", "northgain/cli"}, docker: missing(), wantCode: exitError},
		{name: "start as JSON refused with no repo found", args: []string{"service", "start", "postgres-18", "--repo", "northgain/cli", "--json"}, docker: missing(), wantCode: exitError},
		{name: "stop with the repo named", args: []string{"service", "stop", "postgres-18", "--repo", "northgain/monorepo"}, docker: running(), checkout: outside, wantCode: exitOK},
		{name: "stop with an empty repo is misuse", args: []string{"service", "stop", "postgres-18", "--repo", ""}, docker: running(), wantCode: exitError},
		{name: "stop outside a repo lists the repos running it", args: []string{"service", "stop", "postgres-18"}, docker: running(), checkout: outside, wantCode: exitError},
		{name: "start warns of a clone git cannot place", args: []string{"service", "start", "postgres-18", "--repo", "northgain/monorepo"}, docker: missing(), checkout: unplaced, wantCode: exitError},
		{name: "start of an unknown service warns of a clone git cannot place", args: []string{"service", "start", "redis-8"}, docker: missing(), checkout: besideUnplaced, wantCode: exitError},
		{name: "stop of a repo that has none lists the repos that do", args: []string{"service", "stop", "postgres-18", "--repo", "northgain/monorep"}, docker: running(), wantCode: exitError},
		{name: "restart with the repo named", args: []string{"service", "restart", "postgres-18", "--repo", "northgain/monorepo"}, docker: running(), checkout: outside, wantCode: exitOK},
		{name: "stop of a service no agent uses", args: []string{"service", "stop", "postgres-18"}, docker: running(), wantCode: exitOK},
		{name: "stop as JSON", args: []string{"service", "stop", "postgres-18", "--json"}, docker: running(), wantCode: exitOK},
		{name: "stop of a missing service", args: []string{"service", "stop", "postgres-18"}, docker: &servicetest.Docker{}, wantCode: exitOK},
		{name: "stop of a used service with no terminal exits 2", args: []string{"service", "stop", "postgres-18"}, docker: used(), wantCode: exitCheckFoundWork},
		{name: "stop of a used service as JSON with no yes exits 2", args: []string{"service", "stop", "postgres-18", "--json"}, docker: used(), wantCode: exitCheckFoundWork},
		{name: "stop of a used service with yes", args: []string{"service", "stop", "postgres-18", "--yes", "--json"}, docker: used(), wantCode: exitOK},
		{name: "stop of a name no service can have is misuse", args: []string{"service", "stop", "Postgres"}, docker: running(), wantCode: exitError},
		{name: "restart stops then starts", args: []string{"service", "restart", "postgres-18"}, docker: running(), wantCode: exitOK},
		{name: "restart of a used service with no terminal exits 2", args: []string{"service", "restart", "postgres-18"}, docker: used(), wantCode: exitCheckFoundWork},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.checkout.Copies == nil {
				tt.checkout.Copies = []ng.ServiceCopy{servicetest.Postgres()}
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Services: serviceApp(tt.docker, tt.checkout), Now: func() time.Time { return time.Time{} }}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_ServiceStopOnATerminalNamesTheAgentsThenStopsOnlyOnYes(t *testing.T) {
	tests := []struct {
		answer      string
		wantEnd     string
		wantStopped bool
	}{
		{answer: "y", wantEnd: "Stopped postgres-18 of northgain/monorepo.\r\n", wantStopped: true},
		{answer: "", wantEnd: "Nothing stopped.\r\n"},
	}
	for _, tt := range tests {
		t.Run("answer "+tt.answer, func(t *testing.T) {
			docker := servicetest.Running(servicetest.Postgres().Service)
			docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
			keyboard, terminal := openTerminal(t)
			app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Services: serviceApp(docker, servicetest.Checkout{})}
			code := make(chan int, 1)
			go func() { code <- app.Run(t.Context(), []string{"service", "stop", "postgres-18"}) }()
			p := prompt{keyboard: keyboard, terminal: terminal}

			screen := p.readUntil(t, "[y/N] ")
			p.typeKeys(t, tt.answer+"\r")
			screen += p.readUntil(t, tt.wantEnd)

			if got := within(t, "the stop to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
			if stopped := docker.State == ng.ContainerStopped; stopped != tt.wantStopped {
				t.Errorf("stopped = %t, want %t", stopped, tt.wantStopped)
			}
		})
	}
}
