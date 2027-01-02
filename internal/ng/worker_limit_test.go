package ng

import (
	"slices"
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
	cutShort, ranAgain, wasRunning := stopped, stopped, standing
	wasRunning.WasRunning = true
	cutShort.Standing = &wasRunning
	ranAgain.Harness, ranAgain.LastRun = HarnessResuming, ranAt(5)
	others := []string{"a", "b", "c"}
	tests := []struct {
		name   string
		action RequestAction
		found  StartSnapshot
		others int
		stop   *UserStop
		agreed bool
		// exited means the worker ended after ng looked at it and before it counted.
		exited bool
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
		{name: "a restart of a worker that ended just before the count", action: RequestRestart, found: running, others: 2, exited: true, refused: ReasonLimitReached},
		{name: "a restart cut off between its stop and its start", action: RequestRestart, found: cutShort, others: 3, first: StartContainer},
		{name: "a worker the user stopped", action: RequestStart, found: stopped, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "a restart of a worker the user is stopping", action: RequestRestart, found: running, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "a worker the user stopped, once they agreed", action: RequestStart, found: stopped, stop: &UserStop{Token: own.HubToken}, agreed: true, first: ForgetStop},
		{name: "a worker they stopped after they agreed", action: RequestStart, found: stopped, stop: &UserStop{Token: own.HubToken, At: ranAt(2)}, agreed: true, refused: ReasonStoppedByUser},
		{name: "a worker they stopped again after it ran for their agreement", action: RequestStart, found: ranAgain, stop: &UserStop{Token: own.HubToken}, agreed: true, refused: ReasonStoppedByUser},
		{name: "the user agreeing does not lift the limit", action: RequestStart, found: stopped, others: 2, stop: &UserStop{Token: own.HubToken}, agreed: true, refused: ReasonLimitReached},
		{name: "one ng cannot tell the user stopped", action: RequestStart, found: stopped, stop: &UserStop{Unread: true}, refused: ReasonCheckFailed},
		{name: "one ng cannot tell the user stopped, once they agreed", action: RequestStart, found: stopped, stop: &UserStop{Unread: true}, agreed: true, first: ForgetStop},
		{name: "one made again since the user stopped it", action: RequestStart, found: stopped, stop: &UserStop{Token: tokenOf("before")}, first: ForgetStop},
		{name: "a new one under the name of one the user stopped, since removed", action: RequestStart, found: fresh, stop: &UserStop{Token: own.HubToken}, refused: ReasonStoppedByUser},
		{name: "the same, once they agreed", action: RequestStart, found: fresh, stop: &UserStop{Token: own.HubToken}, agreed: true, first: ForgetStop},
		{name: "a new one under a name ng cannot tell the user stopped", action: RequestStart, found: fresh, stop: &UserStop{Unread: true}, refused: ReasonCheckFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(tt.action)}
			asked.For.UserAgreed, asked.For.AskedAt = tt.agreed, ranAt(1)
			if tt.found.Container == ContainerMissing {
				asked.Instruction = "Fix the build."
			}
			found := tt.found
			found.Workers, found.UserStop = RunningWorkers{Others: others[:tt.others], Itself: found.Container.Up() && !tt.exited}, tt.stop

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
		Workers: RunningWorkers{Others: []string{"a", "b"}}, UserStop: &UserStop{Token: own.HubToken},
	}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind}, settings, found)

	if want := []StartAction{ForgetStop, StartContainer, ResumeHarness, WaitForReady, CheckLogin}; plan.Refused != nil || !slices.Equal(plan.Actions, want) {
		t.Errorf("PlanStart() = %v, refused %+v; want %v", plan.Actions, plan.Refused, want)
	}
}

func TestCountWorkers_CountsEachWorkerThatRunsOrIsBeingStartedOnce(t *testing.T) {
	container := func(target, kind string, state ContainerState) AgentContainer {
		made := Agent{Target: target, Kind: kind, Harness: "alpha"}
		return AgentContainer{Name: made.Container(), Labels: made.Labels(), State: state}
	}
	containers := []AgentContainer{
		container("runs", WorkerKind, ContainerRunning),
		container("coming-back", WorkerKind, ContainerRestarting),
		container("stopped", WorkerKind, ContainerStopped),
		container("paused", WorkerKind, ContainerPaused),
		container("lead", OrchestratorKind, ContainerRunning),
		container("reviewer", "reviewer", ContainerRunning),
		container("scratch", WorkerKind, ContainerRunning),
	}

	got := CountWorkers("scratch", containers, []string{"scratch", "runs", "starts"})

	if want := []string{"coming-back", "runs", "starts"}; !slices.Equal(got.Others, want) || !got.Itself {
		t.Errorf("CountWorkers() = %+v, want others %v and itself", got, want)
	}
}

func TestPlanStart_AWorkerLeftHalfMadeThatNoLongerFitsTheLimitIsRemoved(t *testing.T) {
	own, _ := ownWorker()
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, MaxWorkers: 1}
	found := StartSnapshot{
		BaseImage: true, Container: ContainerStopped, Existing: withRequest(own, testRequest), Hub: "ng-hub", HubRead: true,
		Standing: &RequestStanding{Stands: true}, Workers: RunningWorkers{Others: []string{"a"}},
	}

	plan := PlanStart(StartRequest{Target: "scratch", Kind: WorkerKind, For: asks(RequestStart), Instruction: "Fix the build."}, settings, found)

	if plan.Refused == nil || plan.Refused.Reason != ReasonLimitReached || !plan.Abandoned || plan.Agent.Target != "scratch" {
		t.Errorf("PlanStart() = %+v, want it refused by the limit and its container removed", plan)
	}
}
