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

// handApp is ng over a Docker with the worker scratch, which owner has unless it is empty, and the orchestrators lead and other.
func handApp(owner string) (App, *agenttest.Docker) {
	docker := agenttest.LeadsWorker()
	worker := ng.HubAgent{Target: "scratch", Role: ng.RoleWorker, TokenHash: docker.Standing.WorkerToken}
	docker.HubOwned = nil
	if owner != "" {
		docker.HubOwned = []ng.HubWorker{{HubAgent: worker, Orchestrator: owner}}
	}
	for _, target := range []string{agenttest.Lead, "other"} {
		lead := agenttest.Joined(ng.Agent{Target: target, Kind: ng.OrchestratorKind, Harness: "fake"})
		docker.Listed = append(docker.Listed, ng.AgentContainer{Name: lead.Container(), Labels: lead.Labels(), State: ng.ContainerRunning})
		docker.HubKnows = append(docker.HubKnows, lead.HubAgent())
	}
	hubs := agenttest.HubUp(agenttest.Hub())
	return App{Hand: agent.Hand{
		Locks: &agenttest.Locks{}, Kinds: agenttest.Kinds{}, Containers: docker, Teams: docker,
		Hubs: agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Containers: hubs, Members: docker},
	}}, docker
}

func TestRun_Hand(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		owner    string
		wantCode int
		wantCall string
	}{
		{name: "hands the worker over", args: []string{"scratch", "lead"}, wantCode: exitOK, wantCall: "hand-worker from  to lead"},
		{name: "hands it over as JSON", args: []string{"scratch", "lead", "--json"}, wantCode: exitOK, wantCall: "hand-worker from  to lead"},
		{name: "one it has already changes nothing", args: []string{"scratch", "lead"}, owner: "lead", wantCode: exitOK},
		{name: "back takes it back", args: []string{"scratch", "--back"}, owner: "lead", wantCode: exitOK, wantCall: "hand-worker from lead to "},
		{name: "back as JSON leaves it no orchestrator", args: []string{"scratch", "--back", "--json"}, owner: "lead", wantCode: exitOK, wantCall: "hand-worker from lead to "},
		{name: "yes takes it from another", args: []string{"scratch", "lead", "--yes"}, owner: "other", wantCode: exitOK, wantCall: "hand-worker from other to lead"},
		{name: "one another has with no one to ask is refused with exit 2", args: []string{"scratch", "lead"}, owner: "other", wantCode: exitCheckFoundWork},
		{name: "an orchestrator is refused", args: []string{"other", "lead"}, wantCode: exitError},
		{name: "an orchestrator and back is misuse", args: []string{"scratch", "lead", "--back"}, wantCode: exitError},
		{name: "a worker alone is misuse", args: []string{"scratch"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, docker := handApp(tt.owner)
			var stdout, stderr bytes.Buffer
			app.Stdout, app.Stderr = &stdout, &stderr

			code := app.Run(t.Context(), append([]string{"hand"}, tt.args...))

			if called := strings.Join(docker.Calls, ", "); code != tt.wantCode || called != tt.wantCall {
				t.Errorf("exit code = %d with the calls %q, want %d and %q", code, called, tt.wantCode, tt.wantCall)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_HandOnATerminalAsksBeforeItTakesAnothersWorker(t *testing.T) {
	for _, tt := range []struct {
		answer, wantEnd string
		wantMoved       bool
	}{
		{answer: "y", wantEnd: "and took it from orchestrator other.\r\n", wantMoved: true},
		{answer: "", wantEnd: "Nothing handed over.\r\n"},
	} {
		t.Run("answer "+tt.answer, func(t *testing.T) {
			app, docker := handApp("other")
			keyboard, terminal := openTerminal(t)
			app.Stdout, app.Stderr, app.Terminal = terminal, terminal, terminal
			code := make(chan int, 1)
			go func() { code <- app.Run(t.Context(), []string{"hand", "scratch", "lead"}) }()
			p := prompt{keyboard: keyboard, terminal: terminal}

			screen := p.readUntil(t, "[y/N] ")
			p.typeKeys(t, tt.answer+"\r")
			screen += p.readUntil(t, tt.wantEnd)

			if got := within(t, "the handover to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
			if moved := slices.Contains(docker.Calls, "hand-worker from other to lead"); moved != tt.wantMoved {
				t.Errorf("moved = %t, want %t", moved, tt.wantMoved)
			}
		})
	}
}
