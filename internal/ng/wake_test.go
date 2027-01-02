package ng

import (
	"errors"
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

func listedAt(state AgentState, created time.Time) ListedAgent {
	token := HashToken(NewSecret("a token"))
	return ListedAgent{Agent: Agent{Target: "api-42", Kind: WorkerKind, Hub: "ng-hub", HubToken: token}, Activity: Activity{State: state}, Created: created}
}

func TestPlanWakes(t *testing.T) {
	const hub = "ng-hub"
	made := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	now := made.Add(time.Hour)
	agent := func(state AgentState) ListedAgent { return listedAt(state, made) }
	elsewhere, unread := agent(AgentDone), agent(AgentDone).NotRead(errors.New("docker is busy"))
	elsewhere.Hub = "ng-hub-other"
	unread.State = AgentDone
	pending := []PendingMessages{{Target: "api-42", Newest: 7}}
	wokenFor := []PendingMessages{{Target: "api-42", Newest: 7, WokenAt: now.Add(-time.Minute)}}
	restarted := agent(AgentDone)
	restarted.Started = now.Add(-time.Second)
	tests := []struct {
		name    string
		agents  []ListedAgent
		pending []PendingMessages
		woken   Woken
		want    []Wake
	}{
		{name: "an agent that is done is woken", agents: []ListedAgent{agent(AgentDone)}, pending: pending, want: []Wake{{Agent: agent(AgentDone), WakeFor: WakeFor{Newest: 7}}}},
		{name: "a blocked agent is not", agents: []ListedAgent{agent(AgentBlocked)}, pending: pending},
		{name: "a stopped agent waits until it runs", agents: []ListedAgent{agent(AgentStopped)}, pending: pending},
		{name: "an agent whose status was not read is not", agents: []ListedAgent{unread}, pending: pending},
		{name: "an agent of another hub is not", agents: []ListedAgent{elsewhere}, pending: pending},
		{name: "an agent with no message is not", agents: []ListedAgent{agent(AgentDone)}},
		{name: "a message to an agent that is gone wakes no one", pending: pending},
		{
			name: "a wake the hub was not told of is only told again", agents: []ListedAgent{agent(AgentBlocked)}, pending: pending,
			woken: Woken{Created: made, Untold: WakeFor{Newest: 7}, At: now}, want: []Wake{{Agent: agent(AgentBlocked), WakeFor: WakeFor{Newest: 7}, Sent: true}},
		},
		{
			name: "a message right after a wake is left for the agent to read", agents: []ListedAgent{agent(AgentWorking)}, pending: pending,
			woken: Woken{Created: made, At: now.Add(-afterWake + time.Second)},
		},
		{
			name: "one it still has not read then wakes it", agents: []ListedAgent{agent(AgentWorking)}, pending: pending,
			woken: Woken{Created: made, At: now.Add(-afterWake)}, want: []Wake{{Agent: agent(AgentWorking), WakeFor: WakeFor{Newest: 7}}},
		},
		{name: "an agent woken for its newest message is left to read it", agents: []ListedAgent{agent(AgentDone)}, pending: wokenFor},
		{name: "one started again before it read the message is woken again", agents: []ListedAgent{restarted}, pending: wokenFor, want: []Wake{{Agent: restarted, WakeFor: WakeFor{Newest: 7}}}},
		{
			name: "one started again before the hub was told is woken again", agents: []ListedAgent{restarted}, pending: pending,
			woken: Woken{Created: made, Untold: WakeFor{Newest: 7}, At: now.Add(-time.Minute)}, want: []Wake{{Agent: restarted, WakeFor: WakeFor{Newest: 7}}},
		},
		{
			name: "an agent made again was never woken", agents: []ListedAgent{agent(AgentWaiting)}, pending: pending,
			woken: Woken{Created: made.Add(-time.Hour), Untold: WakeFor{Newest: 7}, At: now}, want: []Wake{{Agent: agent(AgentWaiting), WakeFor: WakeFor{Newest: 7}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PlanWakes(hub, WakeSnapshot{Agents: tt.agents, Pending: tt.pending, Woken: map[string]Woken{"api-42": tt.woken}, Now: now})

			same := func(a, b Wake) bool {
				return a.Agent.Target == b.Agent.Target && a.Agent.State == b.Agent.State && a.WakeFor == b.WakeFor && a.Sent == b.Sent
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
		wantFixes  []string
		wantHeld   bool
	}{
		{name: "both up", hub: up, found: RunnerFound{State: RunnerRunning}, agent: agent, wantRunner: RunnerRunning},
		{name: "ng run down", hub: up, found: RunnerFound{State: RunnerMissing}, agent: agent, wantRunner: RunnerMissing, wantFixes: []string{"ng setup"}},
		{name: "the hub down", hub: down, found: RunnerFound{State: RunnerRunning}, agent: agent, wantRunner: RunnerRunning, wantFixes: []string{"ng start <kind> <ticket-or-name>"}},
		{name: "both down", hub: down, found: RunnerFound{State: RunnerMissing}, agent: agent, wantRunner: RunnerMissing, wantFixes: []string{"ng start <kind> <ticket-or-name>", "ng setup"}},
		{name: "both down with no agent that reaches the hub", hub: down, found: RunnerFound{State: RunnerMissing}, agent: older, wantRunner: RunnerMissing},
		{name: "ng cannot tell", hub: up, found: RunnerFound{State: RunnerUnknown, Err: errors.New("permission denied")}, agent: agent, wantRunner: RunnerUnknown, wantFixes: []string{""}},
		{name: "an agent is held", hub: up, found: RunnerFound{State: RunnerRunning, Holds: []WakeHold{draft}}, agent: agent, wantRunner: RunnerRunning, wantHeld: true},
		{name: "no one asked of ng run", hub: up, found: RunnerFound{State: RunnerUnknown}, agent: agent, wantRunner: RunnerUnknown},
		{name: "the holds cannot be read", hub: up, found: RunnerFound{State: RunnerRunning, Err: errors.New("permission denied")}, agent: agent, wantRunner: RunnerRunning, wantFixes: []string{""}},
		{name: "a hold of the agent before this one is not one", hub: up, found: RunnerFound{State: RunnerRunning, Holds: []WakeHold{earlier}}, agent: agent, wantRunner: RunnerRunning},
		{name: "an agent blocked since is not held", hub: up, found: RunnerFound{State: RunnerRunning, Holds: []WakeHold{draft}}, agent: blocked, wantRunner: RunnerRunning},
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

func TestAgent_CanSetAsideOnlyWhereTheDraftComesBackAndNoQuestionTakesTheLine(t *testing.T) {
	draft := PromptOf("half a thought")
	stashing := Agent{StashKey: KeyStash}
	tests := []struct {
		name   string
		agent  Agent
		state  AgentState
		pane   Pane
		prompt Prompt
		want   bool
	}{
		{name: "done", agent: stashing, state: AgentDone, prompt: draft.WithStashFree(), want: true},
		{name: "waiting", agent: stashing, state: AgentWaiting, prompt: draft.WithStashFree(), want: true},
		{name: "nothing typed", agent: stashing, state: AgentDone, prompt: PromptOf("").WithStashFree(), want: true},
		{name: "working, which may ask a question", agent: stashing, state: AgentWorking, prompt: draft.WithStashFree()},
		{name: "blocked", agent: stashing, state: AgentBlocked, prompt: draft.WithStashFree()},
		{name: "made before ng bound a key", state: AgentDone, prompt: draft.WithStashFree()},
		{name: "a stash that is taken or cannot be seen", agent: stashing, state: AgentDone, prompt: draft},
		{name: "full screen, which can hide that the stash is taken", agent: stashing, state: AgentDone, pane: Pane{FullScreen: true}, prompt: draft.WithStashFree()},
		{name: "no prompt", agent: stashing, state: AgentDone, prompt: Prompt{}.WithStashFree()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.agent.CanSetAside(tt.state, tt.pane, tt.prompt); got != tt.want {
				t.Errorf("CanSetAside() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestReportWaking_SaysADraftMayBeSetAsideOnlyWhereNgCan(t *testing.T) {
	held := func(key Key) string {
		agent := Agent{Target: "api-42", Kind: WorkerKind, Hub: "ng-hub", HubToken: HashToken(NewSecret("a token")), StashKey: key}
		found := RunnerFound{State: RunnerRunning, Holds: []WakeHold{{Target: "api-42", Reason: HeldByDraft}}}
		listed := []ListedAgent{{Agent: agent, Activity: Activity{State: AgentDone}}}
		return ReportWaking(HubReport{Container: "ng-hub", State: HubAnswering}, found, listed).Held["api-42"].Detail
	}

	if with, without := held(KeyStash), held(""); !strings.Contains(with, "set most text aside") || strings.Contains(without, "aside") || without == "" {
		t.Errorf("held with a stash says %q and without %q, want only the first to say ng can set text aside", with, without)
	}
}
