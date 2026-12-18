package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func scratchLabels() map[string]string {
	return ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"}.Labels()
}

func TestRun_Rm(t *testing.T) {
	running := agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchLabels(), Runs: true}
	tests := []struct {
		name      string
		args      []string
		docker    agenttest.Docker
		wantCode  int
		wantCalls []string
	}{
		{name: "yes removes a running agent", args: []string{"rm", "scratch", "--yes"}, docker: running, wantCode: exitOK, wantCalls: []string{"remove ng-scratch"}},
		{name: "yes as JSON lists what was done", args: []string{"rm", "scratch", "--yes", "--json"}, docker: running, wantCode: exitOK, wantCalls: []string{"remove ng-scratch"}},
		{name: "a missing agent has nothing to remove", args: []string{"rm", "scratch"}, wantCode: exitOK},
		{name: "no terminal and no yes is refused with exit 2", args: []string{"rm", "scratch"}, docker: running, wantCode: exitCheckFoundWork},
		{name: "json and no yes is refused with exit 2", args: []string{"rm", "scratch", "--json"}, docker: running, wantCode: exitCheckFoundWork},
		{name: "a name ng cannot use is refused", args: []string{"rm", "Scratch", "--yes"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Remove: agent.Remove{Locks: &agenttest.Locks{}, Containers: &docker}}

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
			docker := agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchLabels(), Runs: true}
			keyboard, terminal := openTerminal(t)
			app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Remove: agent.Remove{Locks: &agenttest.Locks{}, Containers: &docker}}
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

func TestRemoveAgentQuestion_SaysWhenTheAgentRuns(t *testing.T) {
	worker := ng.Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		name     string
		question agent.RemoveQuestion
		want     string
	}{
		{name: "stopped", question: agent.RemoveQuestion{Agent: worker}, want: "Remove worker scratch? Its conversation and any unpushed work will be lost."},
		{
			name:     "running",
			question: agent.RemoveQuestion{Agent: worker, Running: true},
			want:     "Remove worker scratch? It is running. Its conversation and any unpushed work will be lost.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := removeAgentQuestion(tt.question); got != tt.want {
				t.Errorf("removeAgentQuestion = %q, want %q", got, tt.want)
			}
		})
	}
}
