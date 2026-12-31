package ng

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAgentState_WakeableOnlyWhileALineCanBeAnswered(t *testing.T) {
	tests := []struct {
		state AgentState
		want  bool
	}{
		{state: AgentWorking, want: true},
		{state: AgentWaiting, want: true},
		{state: AgentDone, want: true},
		{state: AgentBlocked},
		{state: AgentRunning},
		{state: AgentStarting},
		{state: AgentStopped},
		{state: AgentFailed},
		{state: "paused"},
		{state: ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.state), func(t *testing.T) {
			if got := tt.state.Wakeable(); got != tt.want {
				t.Errorf("Wakeable() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestPlanWakes(t *testing.T) {
	const hub = "ng-hub"
	made := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	now := made.Add(time.Hour)
	agent := func(state AgentState) ListedAgent {
		token := HashToken(NewSecret("a token"))
		return ListedAgent{Agent: Agent{Target: "api-42", Kind: WorkerKind, Hub: hub, HubToken: token}, Activity: Activity{State: state}, Created: made}
	}
	elsewhere, unread := agent(AgentDone), agent(AgentDone).NotRead(errors.New("docker is busy"))
	elsewhere.Hub = "ng-hub-other"
	unread.State = AgentDone
	pending := []PendingMessages{{Target: "api-42", Newest: 7}}
	tests := []struct {
		name    string
		agents  []ListedAgent
		pending []PendingMessages
		woken   Woken
		want    []Wake
	}{
		{name: "an agent that is done is woken", agents: []ListedAgent{agent(AgentDone)}, pending: pending, want: []Wake{{Agent: agent(AgentDone), Newest: 7}}},
		{name: "a blocked agent is not", agents: []ListedAgent{agent(AgentBlocked)}, pending: pending},
		{name: "a stopped agent waits until it runs", agents: []ListedAgent{agent(AgentStopped)}, pending: pending},
		{name: "an agent whose status was not read is not", agents: []ListedAgent{unread}, pending: pending},
		{name: "an agent of another hub is not", agents: []ListedAgent{elsewhere}, pending: pending},
		{name: "an agent with no message is not", agents: []ListedAgent{agent(AgentDone)}},
		{name: "a message to an agent that is gone wakes no one", pending: pending},
		{
			name: "a wake the hub was not told of is only told again", agents: []ListedAgent{agent(AgentBlocked)}, pending: pending,
			woken: Woken{Created: made, Untold: 7, At: now}, want: []Wake{{Agent: agent(AgentBlocked), Newest: 7, Typed: true}},
		},
		{
			name: "a message right after a wake is left for the agent to read", agents: []ListedAgent{agent(AgentWorking)}, pending: pending,
			woken: Woken{Created: made, At: now.Add(-afterWake + time.Second)},
		},
		{
			name: "one it still has not read then wakes it", agents: []ListedAgent{agent(AgentWorking)}, pending: pending,
			woken: Woken{Created: made, At: now.Add(-afterWake)}, want: []Wake{{Agent: agent(AgentWorking), Newest: 7}},
		},
		{
			name: "an agent made again was never woken", agents: []ListedAgent{agent(AgentWaiting)}, pending: pending,
			woken: Woken{Created: made.Add(-time.Hour), Untold: 7, At: now}, want: []Wake{{Agent: agent(AgentWaiting), Newest: 7}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PlanWakes(hub, WakeSnapshot{Agents: tt.agents, Pending: tt.pending, Woken: map[string]Woken{"api-42": tt.woken}, Now: now})

			same := func(a, b Wake) bool {
				return a.Agent.Target == b.Agent.Target && a.Agent.State == b.Agent.State && a.Newest == b.Newest && a.Typed == b.Typed
			}
			if !slices.EqualFunc(got, tt.want, same) {
				t.Errorf("PlanWakes() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestReportWaking(t *testing.T) {
	hub := HubFor("v1.0.0", Image{Files: map[string]ImageFile{Dockerfile: {Text: "FROM scratch\n"}}})
	up := HubReport{Container: hub.Container, State: HubAnswering}
	down := hub.Report(HubContainer{})
	made := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	agent := ListedAgent{
		Agent:    Agent{Target: "api-42", Kind: WorkerKind, Hub: hub.Container, HubToken: HashToken(NewSecret("a token"))},
		Activity: Activity{State: AgentDone}, Created: made,
	}
	blocked, older := agent, agent
	blocked.State = AgentBlocked
	older.Hub, older.HubToken = "", TokenHash{}
	draft := WakeHold{Target: "api-42", Created: made, Reason: HeldByDraft}
	earlier := WakeHold{Target: "api-42", Created: made.Add(-time.Hour), Reason: HeldByDraft}
	tests := []struct {
		name       string
		hub        HubReport
		found      RunnerFound
		agent      ListedAgent
		wantRunner RunnerState
		// wantFixes is each problem's fix.
		wantFixes []string
		wantHeld  bool
	}{
		{name: "both up", hub: up, found: RunnerFound{Runs: true}, agent: agent, wantRunner: RunnerRunning},
		{name: "ng run down", hub: up, agent: agent, wantRunner: RunnerMissing, wantFixes: []string{"ng run"}},
		{name: "the hub down", hub: down, found: RunnerFound{Runs: true}, agent: agent, wantRunner: RunnerRunning, wantFixes: []string{"ng start <kind> <ticket-or-name>"}},
		{name: "both down", hub: down, agent: agent, wantRunner: RunnerMissing, wantFixes: []string{"ng start <kind> <ticket-or-name>", "ng run"}},
		{name: "both down with no agent that reaches the hub", hub: down, agent: older, wantRunner: RunnerMissing},
		{name: "ng cannot tell", hub: up, found: RunnerFound{Err: errors.New("permission denied")}, agent: agent, wantRunner: RunnerUnknown, wantFixes: []string{""}},
		{name: "an agent is held", hub: up, found: RunnerFound{Runs: true, Holds: []WakeHold{draft}}, agent: agent, wantRunner: RunnerRunning, wantHeld: true},
		{name: "a hold a runner that ended left is not one", hub: up, found: RunnerFound{Holds: []WakeHold{draft}}, agent: agent, wantRunner: RunnerMissing, wantFixes: []string{"ng run"}},
		{name: "a hold of the agent before this one is not one", hub: up, found: RunnerFound{Runs: true, Holds: []WakeHold{earlier}}, agent: agent, wantRunner: RunnerRunning},
		{name: "an agent blocked since is not held", hub: up, found: RunnerFound{Runs: true, Holds: []WakeHold{draft}}, agent: blocked, wantRunner: RunnerRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ReportWaking(tt.hub, tt.found, []ListedAgent{tt.agent})

			var fixes []string
			for _, problem := range got.Problems {
				fixes = append(fixes, problem.Fix)
			}
			if got.Hub != tt.hub.State || got.Runner != tt.wantRunner || !slices.Equal(fixes, tt.wantFixes) {
				t.Errorf("ReportWaking() = %+v, want the runner %s and fixes %q", got, tt.wantRunner, tt.wantFixes)
			}
			if _, held := got.Held["api-42"]; held != tt.wantHeld {
				t.Errorf("held = %t, want %t", held, tt.wantHeld)
			}
		})
	}
}

func TestPrompt_HoldsALineHoweverItIsWrapped(t *testing.T) {
	tests := []struct {
		name   string
		prompt Prompt
		want   bool
	}{
		{name: "whole", prompt: PromptOf(WakeLine()), want: true},
		{name: "wrapped", prompt: PromptOf(strings.Replace(WakeLine(), " ", "\n  ", 3)), want: true},
		{name: "beside other text", prompt: PromptOf("keep this. " + WakeLine())},
		{name: "cut short", prompt: PromptOf(WakeLine()[:20])},
		{name: "empty", prompt: PromptOf(" \n")},
		{name: "not found", prompt: Prompt{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.prompt.Holds(WakeLine()); got != tt.want {
				t.Errorf("Holds() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestPrompt_NeverShowsItsText(t *testing.T) {
	prompt := PromptOf("half a thought")

	if got := fmt.Sprintf("%v %+v %s", prompt, struct{ P Prompt }{prompt}, prompt); strings.Contains(got, "half") {
		t.Errorf("printed as %q, want its text left out", got)
	}
}
