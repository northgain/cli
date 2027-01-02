package ng

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

var (
	//go:embed handed_worker.txt
	handedWorkerText string
	//go:embed handed_to.txt
	handedToText string
	//go:embed handed_from.txt
	handedFromText string
	//go:embed question_closed.txt
	questionClosedText string
)

// HandAction is one step of handing a worker over or taking it back.
type HandAction string

// The steps, of which a run takes at most one.
const (
	HandWorker     HandAction = "hand-worker"
	TakeWorkerBack HandAction = "take-worker-back"
)

// Handover moves one worker: from the orchestrator it has, empty for none, to another, whose zero value takes the worker back.
type Handover struct {
	Worker HubAgent
	From   string
	To     HubAgent
}

// HandAnswer is the JSON that the hidden ng hub hand prints. A worker that moved since it was looked at is an answer, not a failure.
type HandAnswer struct {
	Moved bool `json:"moved"`
}

// HandSnapshot is the agents a handover is about, and what the hub knows of them.
type HandSnapshot struct {
	// Hub is the container of this ng's hub, and HubDown why it cannot be asked, or nil when Known and Workers are what it said.
	Hub     string
	HubDown *Diagnostic
	Worker  Agent
	// To is the agent to hand the worker to, and nil to take the worker back.
	To *Agent
	// Known is every agent the hub knows, and Workers whose each worker is.
	Known   []HubAgent
	Workers []HubWorker
}

// HandPlan is what hands the worker over or takes it back. Refused is why it cannot be, and is nil when it can.
type HandPlan struct {
	Actions  []HandAction
	Handover Handover
	// Asks means another orchestrator has the worker, so it moves only once the user says so.
	Asks    bool
	Refused *Diagnostic
}

// PlanHand compares whose the worker is to whose the user wants it to be. It plans nothing when they are the same.
func PlanHand(found HandSnapshot) HandPlan {
	if refused := found.refused(); refused != nil {
		return HandPlan{Refused: refused}
	}
	over := Handover{Worker: found.Worker.HubAgent(), From: found.Worker.OwnerIn(found.Workers)}
	plan := HandPlan{Handover: over}
	if found.To == nil {
		if over.From != "" {
			plan.Actions = []HandAction{TakeWorkerBack}
		}
		return plan
	}
	plan.Handover.To = found.To.HubAgent()
	if over.From != found.To.Target {
		plan.Actions, plan.Asks = []HandAction{HandWorker}, over.From != ""
	}
	return plan
}

// OwnerIn is the orchestrator a has among workers, and empty for none. An agent made again under a worker's name has another token, and is no one's.
func (a Agent) OwnerIn(workers []HubWorker) string {
	at := slices.IndexFunc(workers, func(w HubWorker) bool { return w.HubAgent == a.HubAgent() })
	if at < 0 {
		return ""
	}
	return workers[at].Orchestrator
}

// NotHanded is why an agent of a's kind is never handed over, and is nil for one that may be.
func (a Agent) NotHanded() *Diagnostic {
	if RoleOf(a.Kind) != RoleOrchestrator {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "Only a worker can be handed over, not " + a.Named(),
		Fix:      "ng ls",
	}
}

func (s HandSnapshot) refused() *Diagnostic {
	if refused := s.Worker.NotHanded(); refused != nil {
		return refused
	}
	if refused := s.unreached(s.Worker); refused != nil || s.To == nil {
		return refused
	}
	if RoleOf(s.To.Kind) != RoleOrchestrator {
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  s.To.Named() + " is not an orchestrator, so it cannot have workers",
			Fix:      "ng ls",
		}
	}
	return s.unreached(*s.To)
}

// unreached is why the hub cannot link an agent: it has no token there, the hub is down, or the hub does not know it.
func (s HandSnapshot) unreached(a Agent) *Diagnostic {
	if cannot := a.cannotJoin(s.Hub); cannot != nil {
		cannot.Severity = SeverityError
		return cannot
	}
	if s.HubDown != nil {
		return s.HubDown
	}
	if slices.Contains(s.Known, a.HubAgent()) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotRunning,
		Summary:  "The hub does not know " + a.Named() + " yet",
		Detail:   "The hub was down, or not this ng's, when the agent was started.",
		Fix:      a.StartCommand(),
	}
}

// MovedMeanwhile refuses a handover when the worker, or an orchestrator it is about, is not as ng found it any more.
func MovedMeanwhile(worker Agent) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  worker.Named() + " or its orchestrator changed meanwhile, so ng left it as it is",
		Fix:      "run this again",
	}
}

// WorkersChanged refuses an orchestrator's read of all its workers when one of them was moved meanwhile, since the answer could show it.
func WorkersChanged() *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "Your workers changed while ng read them",
		Fix:      "call ng_workers again",
	}
}

// LostMidRequest refuses what an orchestrator asked ng to do to a worker that was moved once ng had begun it, so it may be done.
func LostMidRequest(name string) *Diagnostic {
	refused := NotYourWorker(name)
	refused.Detail = "the user moved it after ng began what you asked, so that may have been done"
	return refused
}

// HandCancelled says handing a to the orchestrator to, or taking it back when to is empty, was cancelled before ng knew whether it was done, with the command that finishes it.
func (a Agent) HandCancelled(to string) Diagnostic {
	if to == "" {
		return cancelled("Taking "+a.Named()+" back was cancelled, so its orchestrator may still have it", "ng hand "+a.Target+" --back")
	}
	return cancelled("Handing "+a.Named()+" to orchestrator "+to+" was cancelled, so it may not have it", "ng hand "+a.Target+" "+to)
}

// Owner is the orchestrator that has the worker once a run that was not refused did what applied says, and empty for none.
func (h Handover) Owner(applied []HandAction) string {
	if len(applied) > 0 {
		return h.To.Target
	}
	return h.From
}

// Warning is what the user is told before a worker is taken from one orchestrator for another.
func (h Handover) Warning(worker Agent) Warning {
	return Warning{
		Lines: []string{
			worker.Named() + " is orchestrator " + h.From + "'s.",
			h.To.Target + " will be able to message, read and control it.",
			h.From + " no longer will.",
			"The worker keeps running, with its conversation.",
		},
		Question: "Hand " + worker.Named() + " to orchestrator " + h.To.Target + "?",
	}
}

// Said says whose the worker is once a run that was neither refused nor declined ended, and applied is what it did.
func (h Handover) Said(worker Agent, applied []HandAction) string {
	switch {
	case slices.Contains(applied, HandWorker) && h.From != "":
		return "Handed " + worker.Named() + " to orchestrator " + h.To.Target + ", and took it from orchestrator " + h.From + "."
	case slices.Contains(applied, HandWorker):
		return "Handed " + worker.Named() + " to orchestrator " + h.To.Target + "."
	case slices.Contains(applied, TakeWorkerBack):
		return "Took " + worker.Named() + " back from orchestrator " + h.From + "."
	case h.To.Target != "":
		return worker.Named() + " is already orchestrator " + h.To.Target + "'s."
	}
	return worker.Named() + " has no orchestrator, so there is nothing to take back."
}

// HubNote is what the hub itself tells one agent.
type HubNote struct {
	To, Text string
}

// Notes is what the worker, the orchestrator it goes to and the one it leaves are each told.
func (h Handover) Notes() ([]HubNote, error) {
	said := map[string]any{"Worker": h.Worker.Target, "From": h.From, "To": h.To.Target}
	var notes []HubNote
	for _, one := range []struct{ to, file, text string }{
		{h.Worker.Target, "handed_worker.txt", handedWorkerText},
		{h.To.Target, "handed_to.txt", handedToText},
		{h.From, "handed_from.txt", handedFromText},
	} {
		if one.to == "" {
			continue
		}
		text, err := fill(one.file, one.text, said, nil)
		if err != nil {
			return nil, fmt.Errorf("say that %s was handed over: %w", h.Worker.Target, err)
		}
		notes = append(notes, HubNote{To: one.to, Text: strings.TrimSpace(text)})
	}
	return notes, nil
}

// QuestionClosed tells the asker of a question that its recipient can no longer answer it.
func QuestionClosed(id int64, asker, recipient string) (HubNote, error) {
	text, err := fill("question_closed.txt", questionClosedText, map[string]any{"ID": id, "To": recipient}, nil)
	if err != nil {
		return HubNote{}, fmt.Errorf("say that question %d was closed: %w", id, err)
	}
	return HubNote{To: asker, Text: strings.TrimSpace(text)}, nil
}
