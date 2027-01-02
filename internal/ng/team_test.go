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
