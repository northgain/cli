package ng

import (
	"reflect"
	"strings"
	"testing"
)

func handed(target, kind string) Agent {
	return Agent{Target: target, Kind: kind, Hub: "ng-hub", HubToken: HashToken(NewSecret(target))}
}

func TestPlanHand_SaysWhoCanBeHandedToWhom(t *testing.T) {
	worker, lead, other := handed("api-42", WorkerKind), handed("lead", OrchestratorKind), handed("other", OrchestratorKind)
	noToken, elsewhere := worker, worker
	noToken.Hub, noToken.HubToken = "", TokenHash{}
	elsewhere.Hub = "ng-hub-0123456789abcdef"
	leadWithNoToken := lead
	leadWithNoToken.HubToken = TokenHash{}
	remade := worker.HubAgent()
	remade.TokenHash = HashToken(NewSecret("before"))
	by := func(orchestrator string) []HubWorker {
		return []HubWorker{{HubAgent: worker.HubAgent(), Orchestrator: orchestrator}}
	}
	tests := []struct {
		name   string
		worker Agent
		// to is nil to take the worker back.
		to   *Agent
		owns []HubWorker
		// unknown is an agent the hub does not know yet, and down means the hub cannot be asked.
		unknown string
		down    bool
		want    HandPlan
		// refused is the reason, and says part of its summary.
		refused Reason
		says    string
	}{
		{name: "the user's own worker", worker: worker, to: &lead, want: HandPlan{Actions: []HandAction{HandWorker}}},
		{name: "an agent of another kind", worker: handed("api-42", "review"), to: &lead, want: HandPlan{Actions: []HandAction{HandWorker}}},
		{name: "one the orchestrator has already", worker: worker, to: &lead, owns: by("lead")},
		{name: "one another orchestrator has, once the user says so", worker: worker, to: &lead, owns: by("other"), want: HandPlan{Actions: []HandAction{HandWorker}, Asks: true}},
		{name: "one made again since another had it", worker: worker, to: &lead, owns: []HubWorker{{HubAgent: remade, Orchestrator: "other"}}, want: HandPlan{Actions: []HandAction{HandWorker}}},
		{name: "an orchestrator", worker: other, to: &lead, refused: ReasonUnusable, says: "Only a worker can be handed over, not orchestrator other"},
		{name: "an orchestrator to itself", worker: lead, to: &lead, refused: ReasonUnusable, says: "Only a worker"},
		{name: "an agent with no token", worker: noToken, to: &lead, refused: ReasonOutdated, says: "worker api-42 was made before ng had a hub"},
		{name: "an agent of another ng's hub", worker: elsewhere, to: &lead, refused: ReasonOutdated, says: "not this ng's"},
		{name: "one the hub does not know yet", worker: worker, to: &lead, unknown: "api-42", refused: ReasonNotRunning, says: "does not know worker api-42"},
		{name: "while the hub is down", worker: worker, to: &lead, down: true, refused: ReasonNotRunning, says: "the hub is stopped"},
		{name: "an agent with no token while the hub is down", worker: noToken, to: &lead, down: true, refused: ReasonOutdated, says: "before ng had a hub"},
		{name: "to an agent that is not there", worker: worker, to: &Agent{Target: "lead"}, refused: ReasonNotFound, says: "No agent is named lead"},
		{name: "to a worker", worker: worker, to: new(handed("lead", WorkerKind)), refused: ReasonUnusable, says: "worker lead is not an orchestrator"},
		{name: "to an orchestrator with no token", worker: worker, to: &leadWithNoToken, refused: ReasonOutdated, says: "orchestrator lead was made before ng had a hub"},
		{name: "to an orchestrator the hub does not know yet", worker: worker, to: &lead, unknown: "lead", refused: ReasonNotRunning, says: "does not know orchestrator lead"},
		{name: "back from its orchestrator", worker: worker, owns: by("lead"), want: HandPlan{Actions: []HandAction{TakeWorkerBack}}},
		{name: "back from none", worker: worker},
		{name: "back an orchestrator", worker: lead, refused: ReasonUnusable, says: "Only a worker"},
		{name: "back an agent with no token", worker: noToken, refused: ReasonOutdated, says: "before ng had a hub"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := HandSnapshot{Hub: "ng-hub", Worker: tt.worker, To: tt.to, Workers: tt.owns}
			for _, known := range []Agent{worker, lead, other, tt.worker} {
				if known.Target != tt.unknown {
					found.Known = append(found.Known, known.HubAgent())
				}
			}

			if tt.down {
				found.Known, found.HubDown = nil, &Diagnostic{Severity: SeverityError, Reason: ReasonNotRunning, Summary: "the hub is stopped"}
			}

			got := PlanHand(found)

			if tt.refused != "" {
				if got.Refused == nil || got.Refused.Severity != SeverityError || got.Refused.Reason != tt.refused || !strings.Contains(got.Refused.Summary, tt.says) || len(got.Actions) != 0 {
					t.Errorf("PlanHand() = %+v, refused %+v, want it refused as %s, saying %q", got, got.Refused, tt.refused, tt.says)
				}
				return
			}
			tt.want.Handover = Handover{Worker: tt.worker.HubAgent()}
			if tt.to != nil {
				tt.want.Handover.To = tt.to.HubAgent()
			}
			if len(tt.owns) > 0 && tt.owns[0].HubAgent == tt.worker.HubAgent() {
				tt.want.Handover.From = tt.owns[0].Orchestrator
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("PlanHand() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestHandoverNotes_TellTheWorkerAndEachOrchestratorWhatChanged(t *testing.T) {
	worker, lead := handed("api-42", WorkerKind).HubAgent(), handed("lead", OrchestratorKind).HubAgent()
	tests := []struct {
		name string
		over Handover
		want map[string]string
	}{
		{name: "handed over", over: Handover{Worker: worker, To: lead}, want: map[string]string{"api-42": "handed you to the orchestrator lead. ", "lead": "handed you the worker api-42"}},
		{name: "moved", over: Handover{Worker: worker, From: "other", To: lead},
			want: map[string]string{"api-42": "handed you to the orchestrator lead, and took you from other. ", "lead": "handed you the worker api-42", "other": "took the worker api-42 from you"}},
		{name: "taken back", over: Handover{Worker: worker, From: "lead"}, want: map[string]string{"api-42": "took you back from the orchestrator lead", "lead": "took the worker api-42 from you"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notes, err := tt.over.Notes()

			if err != nil || len(notes) != len(tt.want) {
				t.Fatalf("Notes() = %+v, %v, want one for each of %v", notes, err, tt.want)
			}
			for _, note := range notes {
				if want := tt.want[note.To]; want == "" || !strings.Contains(note.Text, want) || strings.Contains(note.Text, "{{") || strings.Contains(note.Text, "<no value>") {
					t.Errorf("%s is told %q, want it to say %q", note.To, note.Text, want)
				}
			}
		})
	}
}

func TestHandoverSaid_SaysWhoseTheWorkerIsNow(t *testing.T) {
	worker, lead := handed("api-42", WorkerKind), handed("lead", OrchestratorKind).HubAgent()
	tests := []struct {
		name    string
		over    Handover
		applied []HandAction
		want    string
	}{
		{name: "handed over", over: Handover{To: lead}, applied: []HandAction{HandWorker}, want: "Handed worker api-42 to orchestrator lead."},
		{name: "moved", over: Handover{From: "other", To: lead}, applied: []HandAction{HandWorker}, want: "Handed worker api-42 to orchestrator lead, and took it from orchestrator other."},
		{name: "already there", over: Handover{From: "lead", To: lead}, want: "worker api-42 is already orchestrator lead's."},
		{name: "taken back", over: Handover{From: "lead"}, applied: []HandAction{TakeWorkerBack}, want: "Took worker api-42 back from orchestrator lead."},
		{name: "no one's", want: "worker api-42 has no orchestrator, so there is nothing to take back."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.over.Said(worker, tt.applied); got != tt.want {
				t.Errorf("Said() = %q, want %q", got, tt.want)
			}
		})
	}
}
