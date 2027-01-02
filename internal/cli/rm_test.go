package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestRun_Rm(t *testing.T) {
	running := agenttest.Ready(agenttest.Scratch())
	tests := []struct {
		name      string
		args      []string
		docker    agenttest.Docker
		down      bool
		wantCode  int
		wantCalls []string
	}{
		{name: "yes removes a running agent", args: []string{"rm", "scratch", "--yes"}, docker: running, wantCode: exitOK, wantCalls: []string{"remove ng-scratch", "leave-hub scratch"}},
		{name: "yes as JSON lists what was done", args: []string{"rm", "scratch", "--yes", "--json"}, docker: running, wantCode: exitOK, wantCalls: []string{"remove ng-scratch", "leave-hub scratch"}},
		{name: "a hub that is down leaves the token to the next start, and warns", args: []string{"rm", "scratch", "--yes"}, docker: running, down: true, wantCode: exitOK, wantCalls: []string{"remove ng-scratch"}},
		{name: "a missing agent has nothing to remove", args: []string{"rm", "scratch"}, wantCode: exitOK},
		{name: "no terminal and no yes is refused with exit 2", args: []string{"rm", "scratch"}, docker: running, wantCode: exitCheckFoundWork},
		{name: "json and no yes is refused with exit 2", args: []string{"rm", "scratch", "--json"}, docker: running, wantCode: exitCheckFoundWork},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			hubs := agenttest.HubUp(agenttest.Hub())
			if tt.down {
				hubs.Container = ng.HubContainer{}
			}
			remove := agent.Remove{Locks: &agenttest.Locks{}, Reading: readingOf(&docker), Hubs: agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Containers: hubs, Members: &docker}, UserStops: &agenttest.UserStops{}}
			app := App{Stdout: &stdout, Stderr: &stderr, Remove: remove}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !slices.Equal(docker.Calls, tt.wantCalls) {
				t.Errorf("calls = %v, want %v", docker.Calls, tt.wantCalls)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_RmOnATerminalAsksThenRemovesOnlyOnYes(t *testing.T) {
	tests := []struct {
		answer      string
		wantEnd     string
		wantRemoved bool
	}{
		{answer: "y", wantEnd: "Removed worker scratch.\r\n", wantRemoved: true},
		{answer: "", wantEnd: "Nothing removed.\r\n"},
		{answer: "n", wantEnd: "Nothing removed.\r\n"},
	}
	for _, tt := range tests {
		t.Run("answer "+tt.answer, func(t *testing.T) {
			docker := agenttest.Ready(agenttest.Scratch())
			keyboard, terminal := openTerminal(t)
			app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Remove: agent.Remove{Locks: &agenttest.Locks{}, Reading: readingOf(&docker), UserStops: &agenttest.UserStops{}}}
			code := make(chan int, 1)
			go func() { code <- app.Run(t.Context(), []string{"rm", "scratch"}) }()
			p := prompt{keyboard: keyboard, terminal: terminal}

			screen := p.readUntil(t, "[y/N] ")
			p.typeKeys(t, tt.answer+"\r")
			screen += p.readUntil(t, tt.wantEnd)

			if got := within(t, "the removal to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
			if removed := docker.Container == ng.ContainerMissing; removed != tt.wantRemoved {
				t.Errorf("removed = %t, want %t", removed, tt.wantRemoved)
			}
		})
	}
}

func TestRun_RmOnATerminalListsTheCommitsItWouldLose(t *testing.T) {
	cloning := agenttest.Scratch()
	cloning.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api")}
	docker := agenttest.Ready(cloning)
	docker.Printed = map[string]string{cloning.Clones()[0].Dir: agenttest.LostArchive(map[string]string{"commits": "def5678 fix the login\x00"})}
	keyboard, terminal := openTerminal(t)
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Remove: agent.Remove{Locks: &agenttest.Locks{}, Reading: readingOf(&docker), UserStops: &agenttest.UserStops{}}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), []string{"rm", "scratch"}) }()
	p := prompt{keyboard: keyboard, terminal: terminal}

	screen := p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "n\r")
	within(t, "the removal to end", func() int { return <-code })

	if !strings.Contains(screen, "1 commit not pushed\r\n      def5678 fix the login") {
		t.Errorf("the question is %q, want the commit in it", screen)
	}
}
