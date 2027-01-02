package agent

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func (w *world) workers() Workers {
	return Workers{
		List: List{Containers: w.docker}, Heads: w.docker, Secrets: w.docker, Settings: w.settings, Starts: w.locks,
		Requests: w.docker, Hub: agenttest.Hub(), Owners: w.docker, Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}},
	}
}

// teamWorld holds api-42, a worker of lead's blocked on a question, done, which finished, and users, which is the user's.
func teamWorld() (w *world, known []ng.HubWorker) {
	w = requestWorld()
	blocked := agenttest.Joined(ng.Agent{Target: "api-42", Kind: ng.WorkerKind, Harness: "fake", OnTicket: true, TicketTitle: "Fix it", Repos: []ng.Repo{agenttest.Monorepo()}})
	done := agenttest.Joined(ng.Agent{Target: "done", Kind: ng.WorkerKind, Harness: "fake"})
	users := ng.Agent{Target: "users", Kind: ng.WorkerKind, Harness: "fake"}
	for _, a := range []ng.Agent{blocked, done, users} {
		w.docker.Listed = append(w.docker.Listed, ng.AgentContainer{Name: a.Container(), Labels: a.Labels(), State: ng.ContainerRunning})
	}
	w.docker.Container = ng.ContainerRunning
	w.docker.Env = map[string]string{ng.GitTokenEnv: "ghp_s3cret"}
	w.docker.Activities = map[string]ng.Activity{
		"ng-api-42": {State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Push with ghp_s3cret?"}, "ng-done": {State: ng.AgentDone}, "ng-users": {State: ng.AgentBlocked, Message: "The user's secret plan?"},
	}
	w.docker.Heads = map[string]ng.CloneHead{"ng-api-42:/home/agent/api-42": {Branch: "42-fix-it"}}
	for _, a := range []ng.Agent{blocked, done} {
		known = append(known, ng.HubWorker{HubAgent: a.HubAgent(), Orchestrator: agenttest.Lead})
	}
	known = append(known, ng.HubWorker{HubAgent: users.HubAgent(), Orchestrator: "other"})
	w.docker.HubOwned = known
	return w, known
}

func TestWorkers_AreTheOrchestratorsOwnWithTheirQuestionTicketAndBranch(t *testing.T) {
	w, known := teamWorld()
	known = append(known, ng.HubWorker{HubAgent: ng.HubAgent{Target: "gone", Role: ng.RoleWorker, TokenHash: ng.HashToken(ng.NewSecret("gone"))}, Orchestrator: agenttest.Lead})
	w.docker.HubOwned = known
	w.locks.Starting = []string{"starting", "done"}

	got, err := w.workers().Run(t.Context(), WorkersInput{For: agenttest.Asked(ng.RequestWorkers), Known: known})

	room := agenttest.AddedSettings().Held.MaxWorkers - 4
	want := ng.TeamShown{MayStart: &room, Workers: []ng.WorkerShown{
		{Worker: "api-42", State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Push with [redacted]?", Ticket: "api-42", Title: "Fix it",
			Repos: []ng.WorkerRepo{{Repo: agenttest.Monorepo().Name, CloneHead: ng.CloneHead{Branch: "42-fix-it"}}}},
		{Worker: "done", State: ng.AgentDone},
		{Worker: "gone", State: ng.AgentGone},
	}}
	if err != nil || len(got.Diagnostics) != 0 || !reflect.DeepEqual(got.Team, want) {
		t.Errorf("Run() = %+v, %v, want %+v", got, err, want)
	}
	if !slices.Equal(w.docker.Calls, []string{"begin-request"}) {
		t.Errorf("it ran %q, want nothing in any worker", w.docker.Calls)
	}
}

func TestWorkers_SayWhatCouldNotBeRead(t *testing.T) {
	w, known := teamWorld()
	w.docker.Heads = nil
	w.settings.Held.File.Exists = false

	got, err := w.workers().Run(t.Context(), WorkersInput{For: agenttest.Asked(ng.RequestWorkers), Known: known[:1]})

	if err != nil || len(got.Team.Workers) != 1 || got.Team.Workers[0].Repos[0].Unread == "" || got.Team.Workers[0].Message == "" {
		t.Errorf("Run() = %+v, %v, want the worker with its question, and its branch said not to be read", got, err)
	}
	if got.Team.MayStart != nil || len(got.Diagnostics) != 2 || got.Diagnostics[0].Detail == "" || ng.Stopped(got.Diagnostics) {
		t.Errorf("it says %v more may start, with %+v; want a warning of each, the first saying why", got.Team.MayStart, got.Diagnostics)
	}
}

func TestWorkers_ShowNothingOfAnAgentMadeAgainUnderAWorkersNameMeanwhile(t *testing.T) {
	w, known := teamWorld()
	workers := w.workers()
	workers.Secrets = replacing{w.docker}

	got, err := workers.Run(t.Context(), WorkersInput{For: agenttest.Asked(ng.RequestWorkers), Known: known[:1]})

	if want := []ng.WorkerShown{{Worker: "api-42", State: ng.AgentGone}}; err != nil || !reflect.DeepEqual(got.Team.Workers, want) {
		t.Errorf("Run() = %+v, %v, want %+v alone", got, err, want)
	}
}

func TestWorkers_LeaveOutOneTheUserTookBackWhileItWasRead(t *testing.T) {
	w, known := teamWorld()
	w.docker.HubOwned = known[1:]
	w.docker.Heads = nil

	got, err := w.workers().Run(t.Context(), WorkersInput{For: agenttest.Asked(ng.RequestWorkers), Known: known})

	if want := []ng.WorkerShown{{Worker: "done", State: ng.AgentDone}}; err != nil || !reflect.DeepEqual(got.Team.Workers, want) || len(got.Diagnostics) != 0 {
		t.Errorf("Run() = %+v, %v, want %+v and nothing of the other", got, err, want)
	}
}

func TestWorkers_AreRefusedToAnOrchestratorThatIsGone(t *testing.T) {
	w, known := teamWorld()
	w.docker.Standing.Stands = false

	got, err := w.workers().Run(t.Context(), WorkersInput{For: agenttest.Asked(ng.RequestWorkers), Known: known})

	if err != nil || !ng.Stopped(got.Diagnostics) || len(got.Team.Workers) != 0 {
		t.Errorf("Run() = %+v, %v, want it refused", got, err)
	}
}

func readForLead(t *testing.T, w *world) (LogsResult, DiffResult, error, error) {
	t.Helper()
	logs, diff := agenttest.Asked(ng.RequestLogs), agenttest.Asked(ng.RequestDiff)
	log, logErr := w.logs().Run(t.Context(), LogsInput{Target: logs.Worker, For: &logs})
	changed, diffErr := Diff{Reading: w.reading()}.Run(t.Context(), DiffInput{Target: diff.Worker, For: &diff})
	return log, changed, logErr, diffErr
}

func TestReading_ForARequestReadsTheOrchestratorsWorkerAndChangesNothing(t *testing.T) {
	w := workerWorld()
	w.docker.Printed = map[string]string{scratchDir: "0\nagent: done\n"}
	w.docker.Shown = "ready\n"

	log, changed, logErr, diffErr := readForLead(t, w)

	if logErr != nil || diffErr != nil || len(log.Entries) != 1 || len(log.Screen) != 1 || ng.Stopped(changed.Diagnostics) {
		t.Errorf("the log is %+v, %v, and the changes %+v, %v; want both read", log, logErr, changed, diffErr)
	}
	if want := []string{"begin-request", "read ng-scratch " + scratchDir, "begin-request"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("it ran %q, want %q alone", w.docker.Calls, want)
	}
}

func TestReading_ForARequestRefusesAnAgentThatIsNotTheOrchestratorsLikeOneThatIsNotThere(t *testing.T) {
	var refusals []ng.Diagnostic
	for name, change := range map[string]func(*agenttest.Docker){
		"another orchestrator's": func(d *agenttest.Docker) { d.Standing.Owner = "other" },
		"one that is not there":  func(d *agenttest.Docker) { d.Container, d.Labels = ng.ContainerMissing, nil },
		"one made again while it was read": func(d *agenttest.Docker) {
			d.Printed = map[string]string{scratchDir: "0\nagent: the user's words\n"}
			d.OnCall = func(call string) {
				if strings.HasPrefix(call, "begin-request") {
					d.Labels = agenttest.ContainerOf("scratch", ng.WorkerKind, ng.ContainerRunning).Labels
				}
			}
		},
	} {
		w := workerWorld()
		change(w.docker)

		log, changed, logErr, diffErr := readForLead(t, w)

		if logErr != nil || diffErr != nil || len(log.Entries) != 0 || len(changed.Repos) != 0 || len(log.Diagnostics) != 1 || len(changed.Diagnostics) != 1 {
			t.Fatalf("%s: the log is %+v, %v, and the changes %+v, %v; want each refused", name, log, logErr, changed, diffErr)
		}
		refusals = append(refusals, log.Diagnostics[0], changed.Diagnostics[0])
	}
	if slices.ContainsFunc(refusals, func(d ng.Diagnostic) bool { return d != *ng.NotYourWorker("scratch") }) {
		t.Errorf("they were refused with %+v, want the same words each time", refusals)
	}
}

// replacing has the user make every agent again, under its name, while its secrets are read.
type replacing struct{ *agenttest.Docker }

func (r replacing) GivenSecrets(ctx context.Context, container string, names []string) ([]ng.Secret, error) {
	for i, c := range r.Listed {
		made, _ := ng.AgentFromLabels(c.Labels)
		made.HubToken = ng.HashToken(ng.NewSecret("made again"))
		r.Listed[i].Labels = made.Labels()
	}
	return r.Docker.GivenSecrets(ctx, container, names) //nolint:wrapcheck // a fake passes on what the other fake says
}
