package ng

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanStart_ForARequestKeepsToTheLimitAndTheUsersStop(t *testing.T) {
	own, standing := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}, MaxWorkers: 2}
	members := HubMembers{Known: []HubAgent{own.HubAgent()}, Made: []HubAgent{own.HubAgent()}}
	fresh := StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", Standing: &RequestStanding{Stands: true}}
	running := StartSnapshot{
		BaseImage: true, Network: true, Hub: "ng-hub", HubRead: true, HubMembers: &members,
		Container: ContainerRunning, Harness: HarnessReady, Existing: own, LastRun: ranAt(0), Standing: &standing,
	}
	stopped := running
	stopped.Container, stopped.Harness = ContainerStopped, HarnessWasReady
	others := []string{"a", "b", "c"}
	tests := []struct {
		name   string
		action RequestAction
		found  StartSnapshot
		others int
		stop   *UserStop
		agreed bool
		// refused is why, and empty for a start that is planned, whose first action is then first.
		refused Reason
		first   StartAction
	}{
		{name: "a new worker under the limit", action: RequestStart, found: fresh, others: 1, first: CreateContainer},
		{name: "a new worker at the limit", action: RequestStart, found: fresh, others: 2, refused: ReasonLimitReached},
		{name: "a stopped worker at the limit", action: RequestStart, found: stopped, others: 2, refused: ReasonLimitReached},
		{name: "a stopped worker under the limit", action: RequestStart, found: stopped, others: 1, first: StartContainer},
		{name: "a restart of a running worker adds none, however many the user started", action: RequestRestart, found: running, others: 3, first: StopFirst},
		{name: "a restart of a stopped worker at the limit", action: RequestRestart, found: stopped, others: 2, refused: ReasonLimitReached},
		{name: "a worker the user stopped", action: RequestStart, found: stopped, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "a restart of a worker the user stopped", action: RequestRestart, found: stopped, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "a restart of a worker the user is stopping", action: RequestRestart, found: running, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "a worker the user stopped, once they agreed", action: RequestStart, found: stopped, stop: &UserStop{Token: own.HubToken}, agreed: true, first: ForgetStop},
		{name: "the user agreeing does not lift the limit", action: RequestStart, found: stopped, others: 2, stop: &UserStop{Token: own.HubToken}, agreed: true, refused: ReasonLimitReached},
		{name: "one ng cannot tell the user stopped", action: RequestStart, found: stopped, stop: &UserStop{Unread: true}, refused: ReasonCheckFailed},
		{name: "one made again since the user stopped it", action: RequestStart, found: stopped, stop: &UserStop{Token: tokenOf("before")}, first: ForgetStop},
		{name: "a new one under the name of one the user stopped and removed", action: RequestStart, found: fresh, stop: &UserStop{Unread: true}, first: ForgetStop},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(tt.action)}
			asked.For.UserAgreed = tt.agreed
			if tt.found.Container == ContainerMissing {
				asked.Instruction = "Fix the build."
			}
			found := tt.found
			found.OtherWorkers, found.UserStop = others[:tt.others], tt.stop

			plan := PlanStart(asked, settings, found)

			if tt.refused != "" {
				if plan.Refused == nil || plan.Refused.Reason != tt.refused || len(plan.Actions) > 0 {
					t.Errorf("PlanStart() = %v, refused %+v; want only %s", plan.Actions, plan.Refused, tt.refused)
				}
				return
			}
			if plan.Refused != nil || len(plan.Actions) == 0 || plan.Actions[0] != tt.first {
				t.Errorf("PlanStart() = %v, refused %+v; want it to begin with %s", plan.Actions, plan.Refused, tt.first)
			}
		})
	}
}

func TestPlanStart_TheUsersOwnStartPassesTheLimitAndForgetsTheirStop(t *testing.T) {
	own, _ := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, MaxWorkers: 1}
	found := StartSnapshot{
		BaseImage: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: own, Hub: "ng-hub", HubRead: true,
		OtherWorkers: []string{"a", "b"}, UserStop: &UserStop{Token: own.HubToken},
	}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind}, settings, found)

	if want := []StartAction{ForgetStop, StartContainer, ResumeHarness, WaitForReady, CheckLogin}; plan.Refused != nil || !slices.Equal(plan.Actions, want) {
		t.Errorf("PlanStart() = %v, refused %+v; want %v", plan.Actions, plan.Refused, want)
	}
}

func TestOtherWorkers_CountsEachOtherWorkerThatRunsOrIsBeingStartedOnce(t *testing.T) {
	container := func(target, kind string, state ContainerState) AgentContainer {
		made := Agent{Target: target, Kind: kind, Harness: "alpha"}
		return AgentContainer{Name: made.Container(), Labels: made.Labels(), State: state}
	}
	containers := []AgentContainer{
		container("runs", WorkerKind, ContainerRunning),
		container("coming-back", WorkerKind, ContainerRestarting),
		container("stopped", WorkerKind, ContainerStopped),
		container("lead", OrchestratorKind, ContainerRunning),
		container("reviewer", "reviewer", ContainerRunning),
		container("scratch", WorkerKind, ContainerRunning),
	}

	got := OtherWorkers("scratch", containers, []string{"scratch", "runs", "starts"})

	if want := []string{"coming-back", "runs", "starts"}; !slices.Equal(got, want) {
		t.Errorf("OtherWorkers() = %v, want %v", got, want)
	}
}

func TestPlanUserStop_RecordsTheStopOfAWorkerAnOrchestratorCouldStart(t *testing.T) {
	own, _ := ownWorker()
	lead, old := own, own
	lead.Kind, old.Hub, old.HubToken = OrchestratorKind, "", TokenHash{}
	tests := []struct {
		name   string
		found  Agent
		state  ContainerState
		before *UserStop
		want   []EndAction
	}{
		{name: "a running worker, before it is stopped", found: own, state: ContainerRunning, want: []EndAction{RecordUserStop, StopContainer}},
		{name: "a worker its orchestrator stopped", found: own, state: ContainerStopped, want: []EndAction{RecordUserStop}},
		{name: "a worker the user stopped before", found: own, state: ContainerStopped, before: &UserStop{Token: own.HubToken}},
		{name: "a record of a worker of that name before it", found: own, state: ContainerStopped, before: &UserStop{Token: tokenOf("before")}, want: []EndAction{RecordUserStop}},
		{name: "a record ng cannot read", found: own, state: ContainerStopped, before: &UserStop{Unread: true}, want: []EndAction{RecordUserStop}},
		{name: "an orchestrator", found: lead, state: ContainerRunning, want: []EndAction{StopContainer}},
		{name: "a worker made before ng had a hub", found: old, state: ContainerRunning, want: []EndAction{StopContainer}},
		{name: "no agent", found: Agent{Target: "scratch"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, refused := PlanUserStop(tt.found, tt.state, tt.before); refused != nil || !slices.Equal(got, tt.want) {
				t.Errorf("PlanUserStop() = %v, refused %+v; want %v", got, refused, tt.want)
			}
		})
	}
}

func TestEnded_RecordingTheUsersStopAloneStopsNothing(t *testing.T) {
	own, _ := ownWorker()
	if got := own.Ended(StopContainer, true, []EndAction{RecordUserStop}); !strings.Contains(got, "already stopped") {
		t.Errorf("Ended() = %q, want it already stopped", got)
	}
}

func TestPlanStart_AWorkerLeftHalfMadeThatNoLongerFitsTheLimitIsRemoved(t *testing.T) {
	own, _ := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, MaxWorkers: 1}
	found := StartSnapshot{
		BaseImage: true, Container: ContainerStopped, Existing: withRequest(own, testRequest), Hub: "ng-hub", HubRead: true,
		Standing: &RequestStanding{Stands: true}, OtherWorkers: []string{"a"},
	}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(RequestStart), Instruction: "Fix the build."}, settings, found)

	if plan.Refused == nil || plan.Refused.Reason != ReasonLimitReached || !plan.Abandoned || plan.Agent.Target != "scratch" {
		t.Errorf("PlanStart() = %+v, want it refused by the limit and its container removed", plan)
	}
}
