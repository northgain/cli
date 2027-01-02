package ng

import (
	"strings"
	"testing"
)

func TestTeamOf_IsTheOrchestratorsOwnWorkersByTheirTokens(t *testing.T) {
	worker := func(target, token string) Agent {
		return Agent{Target: target, Kind: WorkerKind, Hub: "ng-hub", HubToken: HashToken(NewSecret(token))}
	}
	owned := func(a Agent, by string) HubWorker { return HubWorker{HubAgent: a.HubAgent(), Orchestrator: by} }
	works := Activity{State: AgentWorking}
	known := []HubWorker{owned(worker("a", "a"), "lead"), owned(worker("gone", "gone"), "lead"), owned(worker("remade", "old"), "lead"), owned(worker("theirs", "theirs"), "other")}
	agents := []ListedAgent{{Agent: worker("a", "a"), Activity: works}, {Agent: worker("remade", "new"), Activity: works}, {Agent: worker("theirs", "theirs"), Activity: works}}

	got := TeamOf("lead", known, agents)

	if len(got) != 3 || got[0].Target != "a" || got[0].Listed == nil || got[1].Target != "gone" || got[1].Listed != nil || got[2].Target != "remade" || got[2].Listed != nil {
		t.Errorf("TeamOf() = %+v, want a found, and gone and the one made again with no agent", got)
	}
	if count := CountTeam(got); count != (TeamCount{Workers: 3, Working: 1}) {
		t.Errorf("CountTeam() = %+v, want 3 workers, one of them working", count)
	}
}

func TestTeamWorker_ShownHoldsNoSecretOfTheWorkers(t *testing.T) {
	secrets := []Secret{NewSecret("ghp_s3cret")}

	worker := TeamWorker{Target: "a", Listed: &ListedAgent{Activity: Activity{State: AgentBlocked, Message: "May I push with ghp_s3cret?"}}}

	got := worker.Shown([]WorkerRepo{{CloneHead: CloneHead{Branch: "fix-ghp_s3cret\x1b[2J"}}}, secrets)

	if text := encoded(got); strings.Contains(text, "s3cret") || strings.Contains(text, `\u001b`) || !strings.Contains(got.Message, "May I push") {
		t.Errorf("Shown() = %s, want the message and the branch without the token or control characters", text)
	}
}

func TestTeamPlace_ReachesOnlyItsOwnTeam(t *testing.T) {
	lead := TeamPlace{Target: "lead", Role: RoleOrchestrator}
	first := TeamPlace{Target: "first", Role: RoleWorker, Orchestrator: "lead"}
	second := TeamPlace{Target: "second", Role: RoleWorker, Orchestrator: "lead"}
	alone := TeamPlace{Target: "alone", Role: RoleWorker}
	for _, tt := range []struct {
		name     string
		from, to TeamPlace
		reaches  bool
	}{
		{name: "a worker and its orchestrator", from: first, to: lead, reaches: true},
		{name: "two workers of one orchestrator", from: first, to: second, reaches: true},
		{name: "an agent and itself", from: lead, to: lead},
		{name: "another orchestrator's worker", from: first, to: TeamPlace{Target: "theirs", Role: RoleWorker, Orchestrator: "other"}},
		{name: "another orchestrator", from: first, to: TeamPlace{Target: "other", Role: RoleOrchestrator}},
		{name: "two orchestrators", from: lead, to: TeamPlace{Target: "other", Role: RoleOrchestrator}},
		{name: "a worker with no orchestrator and an orchestrator", from: alone, to: lead},
		{name: "two workers with no orchestrator", from: alone, to: TeamPlace{Target: "idle", Role: RoleWorker}},
		{name: "an agent that is gone", from: lead, to: TeamPlace{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if there, back := tt.from.Reaches(tt.to), tt.to.Reaches(tt.from); there != tt.reaches || back != tt.reaches {
				t.Errorf("Reaches = %t, and %t the other way round, want %t both ways", there, back, tt.reaches)
			}
		})
	}
}

func TestUnanswerable_LeavesAQuestionToAnAgentThatIsGoneOpen(t *testing.T) {
	lead, worker, other := TeamPlace{Target: "lead", Role: RoleOrchestrator}, TeamPlace{Target: "first", Role: RoleWorker, Orchestrator: "lead"}, TeamPlace{Target: "other", Role: RoleOrchestrator}
	for name, tt := range map[string]struct {
		asker, receiver TeamPlace
		want            bool
	}{
		"both in reach":     {asker: worker, receiver: lead},
		"out of reach":      {asker: worker, receiver: other, want: true},
		"the asker gone":    {receiver: lead, want: true},
		"the receiver gone": {asker: lead},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Unanswerable(tt.asker, tt.receiver); got != tt.want {
				t.Errorf("Unanswerable = %t, want %t", got, tt.want)
			}
		})
	}
}
