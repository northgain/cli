package ng

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const testRequest = "0123456789abcdef0123456789abcdef"

func ranAt(minute int) time.Time {
	return time.Date(2027, 1, 1, 9, minute, 0, 1, time.UTC)
}

func tokenOf(name string) TokenHash { return HashToken(NewSecret(name + "-token")) }

func asks(action RequestAction) *HubRequest {
	return &HubRequest{Key: testRequest, Orchestrator: "lead", OrchestratorToken: tokenOf("lead"), Worker: "scratch", Action: action}
}

// ownWorker is lead's own worker, and standing how lead's request for it stands when it is first begun.
func ownWorker() (Agent, RequestStanding) {
	own := Agent{Target: "scratch", Kind: WorkerKind, Harness: "alpha", Hub: "ng-hub", HubToken: tokenOf("scratch")}
	return own, RequestStanding{LastRun: ranAt(0), Stands: true, Owner: "lead", WorkerToken: own.HubToken}
}

func TestRequestStanding_RefusesAWorkerThatIsNotTheOrchestrators(t *testing.T) {
	own, standing := ownWorker()
	tests := []struct {
		name    string
		found   Agent
		missing bool
		change  func(*RequestStanding)
		// start and other are whether a start, and a stop, a restart or a read, are carried out.
		start, other bool
	}{
		{name: "its own", found: own, start: true, other: true},
		{name: "no such agent", missing: true, start: true},
		{name: "the user's", found: own, change: func(s *RequestStanding) { s.Owner = "" }},
		{name: "another orchestrator's", found: own, change: func(s *RequestStanding) { s.Owner = "other" }},
		{name: "one the user made again since under the same name", found: own, change: func(s *RequestStanding) { s.WorkerToken = tokenOf("before") }},
		{name: "one made before ng had a hub", found: Agent{Target: "scratch", Kind: WorkerKind}, change: func(s *RequestStanding) { s.WorkerToken = TokenHash{} }},
		{name: "one this request made and the hub was not told of", found: withRequest(own, testRequest), change: func(s *RequestStanding) { s.Owner = "" }, start: true, other: true},
		{name: "one this request made under the name of one it had before", found: withRequest(own, testRequest), change: func(s *RequestStanding) { s.WorkerToken = tokenOf("before") }, start: true, other: true},
		{name: "one this request made under the name of another's", found: withRequest(own, testRequest), change: func(s *RequestStanding) { s.Owner, s.WorkerToken = "other", tokenOf("before") }, start: true, other: true},
		{name: "one this request made that has another orchestrator since", found: withRequest(own, testRequest), change: func(s *RequestStanding) { s.Owner = "other" }},
		{name: "one another request made", found: withRequest(own, strings.Repeat("f", 32)), change: func(s *RequestStanding) { s.Owner = "" }},
		{name: "its own, asked for by an orchestrator removed or made again since", found: own, change: func(s *RequestStanding) { s.Stands = false }},
		{name: "its own, once the request was closed", found: own, change: func(s *RequestStanding) { s.Closed = true }},
		{name: "its own, asked for too long ago", found: own, change: func(s *RequestStanding) { s.Expired = true }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stands := standing
			if tt.change != nil {
				tt.change(&stands)
			}
			for action, want := range map[RequestAction]bool{RequestStart: tt.start, RequestStop: tt.other, RequestRestart: tt.other, RequestLogs: tt.other, RequestDiff: tt.other} {
				if refused := stands.Refused(*asks(action), tt.found, !tt.missing); (refused == nil) != want {
					t.Errorf("a %s is refused with %+v, want it carried out: %t", action, refused, want)
				}
			}
		})
	}
}

func withRequest(agent Agent, key string) Agent {
	agent.Request = key
	return agent
}

func TestPlanStart_AbandonsAHalfMadeWorkerOnlyOnceItsAskerIsKnownToBeGone(t *testing.T) {
	own, _ := ownWorker()
	asked := StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(RequestStart)}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}}
	for name, tt := range map[string]struct {
		standing  RequestStanding
		abandoned bool
	}{
		"its asker gone":     {abandoned: true},
		"its request closed": {standing: RequestStanding{Closed: true}},
	} {
		t.Run(name, func(t *testing.T) {
			found := StartSnapshot{Hub: "ng-hub", Container: ContainerStopped, Harness: HarnessNeverReady, Existing: withRequest(own, testRequest), Standing: &tt.standing}

			if plan := PlanStart(asked, settings, found); plan.Refused == nil || plan.Abandoned != tt.abandoned {
				t.Errorf("PlanStart() refuses %+v and abandons it: %t, want it refused and abandoned: %t", plan.Refused, plan.Abandoned, tt.abandoned)
			}
		})
	}
}

func TestPlanStart_ForARequest(t *testing.T) {
	own, standing := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}, MaxWorkers: 6}
	members := HubMembers{Known: []HubAgent{own.HubAgent()}, Made: []HubAgent{own.HubAgent()}}
	fresh := StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", Standing: &RequestStanding{Stands: true}}
	existing := StartSnapshot{
		BaseImage: true, Network: true, Hub: "ng-hub", HubRead: true, HubMembers: &members,
		Container: ContainerRunning, Harness: HarnessReady, Existing: own, LastRun: ranAt(0), Standing: &standing,
	}
	halfMade := existing
	halfMade.Existing, halfMade.Container, halfMade.Harness, halfMade.LastRun = withRequest(own, testRequest), ContainerStopped, HarnessNeverReady, time.Time{}
	halfMade.Standing = &RequestStanding{Stands: true}
	change := func(found StartSnapshot, edit func(*StartSnapshot)) StartSnapshot {
		edit(&found)
		return found
	}
	tests := []struct {
		name        string
		action      RequestAction
		instruction string
		found       StartSnapshot
		want        []StartAction
		refused     Reason
	}{
		{
			name: "a new worker is made its orchestrator's before its harness starts", action: RequestStart, instruction: "Fix the build.", found: fresh,
			want: []StartAction{CreateContainer, SyncHub, LinkWorker, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a new worker under the name of one it had is made its own again", action: RequestStart, instruction: "Fix the build.",
			found: change(fresh, func(s *StartSnapshot) { s.Standing = &standing }),
			want:  []StartAction{CreateContainer, SyncHub, LinkWorker, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a hub that is down is never brought up", action: RequestStart, instruction: "Fix the build.",
			found: change(fresh, func(s *StartSnapshot) { s.HubDown = true }),
			want:  []StartAction{CreateContainer, SyncHub, LinkWorker, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{name: "a new worker on a name with nothing to do is refused", action: RequestStart, found: fresh, refused: ReasonUnusable},
		{name: "its own running worker is left running", action: RequestStart, found: existing, want: []StartAction{CheckLogin}},
		{
			name: "an instruction for a worker that has its prompt is refused", action: RequestStart, instruction: "Now this.",
			found: existing, refused: ReasonAlreadyExists,
		},
		{
			name: "its own stopped worker is resumed", action: RequestStart,
			found: change(existing, func(s *StartSnapshot) { s.Container, s.Harness = ContainerStopped, HarnessWasReady }),
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "one this request left half made is finished", action: RequestStart, instruction: "Fix the build.", found: halfMade,
			want: []StartAction{LinkWorker, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name: "one this request started and someone stopped since is left stopped", action: RequestStart,
			found: change(existing, func(s *StartSnapshot) {
				s.Container, s.Harness, s.LastRun = ContainerStopped, HarnessWasReady, ranAt(5)
			}),
			refused: ReasonUnusable,
		},
		{
			name: "a restart stops a running worker first", action: RequestRestart, found: existing,
			want: []StartAction{StopFirst, StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a restart cut off between its stop and its start only starts", action: RequestRestart,
			found: change(existing, func(s *StartSnapshot) { s.Container, s.Harness = ContainerStopped, HarnessWasReady }),
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a restart that ran before is not run again", action: RequestRestart,
			found: change(existing, func(s *StartSnapshot) { s.LastRun = ranAt(5) }),
			want:  []StartAction{CheckLogin},
		},
		{
			name: "a restart cut off while the harness resumed is finished", action: RequestRestart,
			found: change(existing, func(s *StartSnapshot) { s.Harness, s.LastRun = HarnessResuming, ranAt(5) }),
			want:  []StartAction{ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a restart whose worker went down while the harness resumed is finished", action: RequestRestart,
			found: change(existing, func(s *StartSnapshot) {
				s.Container, s.Harness, s.LastRun = ContainerStopped, HarnessResuming, ranAt(5)
			}),
			want: []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a restart of another's worker stops nothing", action: RequestRestart,
			found: change(existing, func(s *StartSnapshot) {
				s.Standing = &RequestStanding{LastRun: ranAt(0), Stands: true, Owner: "other", WorkerToken: own.HubToken}
			}),
			refused: ReasonNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(tt.action), Instruction: tt.instruction}

			plan := PlanStart(asked, settings, tt.found)

			switch {
			case tt.refused != "":
				if plan.Refused == nil || plan.Refused.Reason != tt.refused || len(plan.Actions) > 0 {
					t.Errorf("PlanStart() = %+v, refused %+v; want only %s", plan.Actions, plan.Refused, tt.refused)
				}
			case plan.Refused != nil || !slices.Equal(plan.Actions, tt.want):
				t.Errorf("PlanStart() = %v, refused %+v; want %v", plan.Actions, plan.Refused, tt.want)
			}
		})
	}
}

func TestPlanStart_WarnsTheUserWhoFinishesARequestedWorkerThatItHasNoInstruction(t *testing.T) {
	own, _ := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}}
	found := StartSnapshot{BaseImage: true, Container: ContainerStopped, Harness: HarnessNeverReady, Existing: withRequest(own, testRequest), Hub: "ng-hub", HubRead: true}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind}, settings, found)

	if plan.Refused != nil || len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0].Summary, "instruction") {
		t.Errorf("PlanStart() warns %+v, refused %+v; want one warning of the instruction", plan.Warnings, plan.Refused)
	}
}

func TestPlanStart_SaysAWorkerStartedMeanwhileMayLackTheInstruction(t *testing.T) {
	own, standing := ownWorker()
	found := StartSnapshot{
		BaseImage: true, Hub: "ng-hub", HubRead: true, HubMembers: &HubMembers{}, Standing: &standing,
		Container: ContainerRunning, Harness: HarnessReady, Existing: withRequest(own, testRequest), LastRun: ranAt(5), Workers: RunningWorkers{Itself: true},
	}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(RequestStart), Instruction: "Fix it."}, StartSettings{Supported: []string{"alpha"}}, found)

	if plan.Refused != nil || len(plan.Warnings) != 1 || plan.Warnings[0].Summary != MayLackInstruction(own).Summary {
		t.Errorf("PlanStart() warns %+v, refused %+v; want one warning of the instruction", plan.Warnings, plan.Refused)
	}
}

func TestHarnessStateOf(t *testing.T) {
	tests := []struct {
		name   string
		status AgentStatus
		runs   bool
		want   HarnessState
	}{
		{name: "nothing said", runs: true, want: HarnessNeverReady},
		{name: "ready and running", status: AgentStatus{Harness: "ready", CameUp: true}, runs: true, want: HarnessReady},
		{name: "ready and ended", status: AgentStatus{Harness: "ready"}, want: HarnessWasReady},
		{name: "ready in its last run and ended", status: AgentStatus{Harness: "ready", SaidAt: ranAt(5)}, want: HarnessWasReady},
		{name: "ready only in a run before its last", status: AgentStatus{Harness: "ready", SaidAt: ranAt(4)}, want: HarnessResuming},
		{name: "coming up again", status: AgentStatus{CameUp: true}, runs: true, want: HarnessResuming},
		{name: "ended while coming up again", status: AgentStatus{CameUp: true}, want: HarnessResuming},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HarnessStateOf(tt.status, tt.runs, ranAt(5).Add(time.Millisecond)); got != tt.want {
				t.Errorf("HarnessStateOf() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanRequestedStop_StopsOnlyTheRunItWasAskedAbout(t *testing.T) {
	own, standing := ownWorker()
	tests := []struct {
		name    string
		state   ContainerState
		lastRun time.Time
		owner   string
		want    []EndAction
		refused Reason
	}{
		{name: "its own running worker", state: ContainerRunning, lastRun: ranAt(0), owner: "lead", want: []EndAction{StopContainer}},
		{name: "one already stopped", state: ContainerStopped, lastRun: ranAt(0), owner: "lead"},
		{name: "one started again since", state: ContainerRunning, lastRun: ranAt(5), owner: "lead", refused: ReasonUnusable},
		{name: "another's", state: ContainerRunning, lastRun: ranAt(0), owner: "other", refused: ReasonNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			standing.Owner = tt.owner

			actions, refused := PlanRequestedStop(*asks(RequestStop), standing, own, AgentContainer{State: tt.state, Started: tt.lastRun})

			if !slices.Equal(actions, tt.want) || (refused == nil) != (tt.refused == "") || refused != nil && refused.Reason != tt.refused {
				t.Errorf("PlanRequestedStop() = %v, %+v, want %v refused with %q", actions, refused, tt.want, tt.refused)
			}
		})
	}
}

func TestStartDetails_AreCheckedAsAStrangers(t *testing.T) {
	good := StartDetails{Harness: "alpha", Model: "opus", Repos: &[]string{"northgain/cli"}, Main: "northgain/cli", Instruction: "Fix it."}
	many := make([]string, mostRequestRepos+1)
	tests := []struct {
		name   string
		worker string
		edit   func(*StartDetails)
		ok     bool
	}{
		{name: "what the form takes", ok: true},
		{name: "nothing but a name", edit: func(d *StartDetails) { *d = StartDetails{} }, ok: true},
		{name: "the longest instruction", edit: func(d *StartDetails) { d.Instruction = strings.Repeat("a", mostInstruction) }, ok: true},
		{name: "a longer instruction", edit: func(d *StartDetails) { d.Instruction = strings.Repeat("a", mostInstruction+1) }},
		{name: "an instruction with a NUL", edit: func(d *StartDetails) { d.Instruction = "a\x00b" }},
		{name: "a name that is an option", worker: "--rm"},
		{name: "a name that is a path", worker: "../x"},
		{name: "a model that is an option", edit: func(d *StartDetails) { d.Model = "--print" }},
		{name: "a harness that is a path", edit: func(d *StartDetails) { d.Harness = "../../x" }},
		{name: "a repo with a control character", edit: func(d *StartDetails) { d.Repos = &[]string{"a\x1b[2J"} }},
		{name: "a main repo with a line end", edit: func(d *StartDetails) { d.Main = "a\nb" }},
		{name: "too many repos", edit: func(d *StartDetails) { d.Repos = &many }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			details, worker := good, "scratch"
			if tt.edit != nil {
				tt.edit(&details)
			}
			if tt.worker != "" {
				worker = tt.worker
			}

			if refused := details.Check(worker); (refused == nil) != tt.ok {
				t.Errorf("Check() = %+v, want it taken: %t", refused, tt.ok)
			}
		})
	}
}

func TestHubRequest_CheckRefusesWhatNgCannotUse(t *testing.T) {
	tests := []struct {
		name string
		edit func(*HubRequest)
		ok   bool
	}{
		{name: "a stop", edit: func(*HubRequest) {}, ok: true},
		{name: "a key that is an option", edit: func(r *HubRequest) { r.Key = "--rm" }},
		{name: "a worker no agent is named", edit: func(r *HubRequest) { r.Worker = "--rm" }},
		{name: "an orchestrator no agent is named", edit: func(r *HubRequest) { r.Orchestrator = "" }},
		{name: "an action ng does not know", edit: func(r *HubRequest) { r.Action = "rebuild" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := *asks(RequestStop)
			tt.edit(&request)

			if err := request.Check(); (err == nil) != tt.ok {
				t.Errorf("Check() = %v, want it accepted: %t", err, tt.ok)
			}
		})
	}
}

func TestHubRequest_StartRequest(t *testing.T) {
	request := asks(RequestStart)
	request.Details = `{"harness":"alpha","model":"opus","repos":[],"instruction":"Fix it."}`

	asked, refused := request.StartRequest()

	if refused != nil || asked.Kind != WorkerKind || asked.Target != "scratch" || asked.Repos.Pick != ReposNone || asked.Instruction != "Fix it." || asked.For == nil {
		t.Errorf("StartRequest() = %+v, %+v; want a worker with no repos and its instruction", asked, refused)
	}
	for _, details := range []string{`{"kind":"orchestrator"}`, `{"model":"--print"}`, `nonsense`} {
		request.Details = details
		if _, refused := request.StartRequest(); refused == nil {
			t.Errorf("StartRequest() of %s is taken, want it refused", details)
		}
	}
}

func TestRequestAnswer_IsWholeJSONTheHubKeepsHoweverLongItsProblemsAre(t *testing.T) {
	long := strings.Repeat("\x01é", MostHubText)
	answer := RequestAnswer{Said: "no", Problems: slices.Repeat([]Diagnostic{{Summary: long, Detail: long, Fix: long}}, 40)}

	text := answer.Encode()

	read, err := ParseRequestAnswer(text)
	if err != nil || len(text) > MostHubText || read.Said != "no" || len(read.Problems) == 0 {
		t.Errorf("Encode() is %d bytes with %d problems, %v; want whole JSON of at most %d with a problem", len(text), len(read.Problems), err, MostHubText)
	}
}

func TestRequestAnswer_NeverLeavesOutTheErrorThatFailedIt(t *testing.T) {
	answer := RequestAnswer{Problems: append(slices.Repeat([]Diagnostic{{Severity: SeverityWarning, Summary: "a mirror could not be fetched"}}, 40), Diagnostic{Severity: SeverityError, Summary: "why it failed"})}

	read, err := ParseRequestAnswer(answer.Encode())

	if err != nil || !Stopped(read.Problems) {
		t.Errorf("Encode() keeps %+v, %v, want the error among them", read.Problems, err)
	}
}

func TestWithInstruction_KeepsTheInstructionAsItWasGiven(t *testing.T) {
	got := WithInstruction("# Worker\n", "Use {{.Ticket.ID}} as it is.")

	if !strings.HasPrefix(got, "# Worker\n") || !strings.Contains(got, "\nUse {{.Ticket.ID}} as it is.\n") {
		t.Errorf("WithInstruction() = %q", got)
	}
}

func TestStartRequest_HasWorkOnATicketOrWithAnInstructionUnlessItsOrchestratorsIsMissing(t *testing.T) {
	tests := []struct {
		name  string
		asked StartRequest
		agent Agent
		want  bool
	}{
		{name: "on a ticket", agent: Agent{OnTicket: true}, want: true},
		{name: "on a name with an instruction", asked: StartRequest{Instruction: "Fix the build."}, want: true},
		{name: "on a name with a blank instruction", asked: StartRequest{Instruction: " \n"}, want: false},
		{name: "on a name with none", want: false},
		{name: "a requested worker on a ticket, started by its orchestrator", asked: StartRequest{For: &HubRequest{}}, agent: Agent{OnTicket: true, Request: "k1"}, want: true},
		{name: "a requested worker on a ticket, started by the user", agent: Agent{OnTicket: true, Request: "k1"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.asked.HasWork(tt.agent); got != tt.want {
				t.Errorf("HasWork() = %t, want %t", got, tt.want)
			}
		})
	}
}
