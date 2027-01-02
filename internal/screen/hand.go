package screen

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// mostLeads is how many orchestrators the box lists at once, so it fits the smallest screen.
const mostLeads = 6

// handing is the box that hands a worker over. Its orchestrators are those there as it opened, so none moves under the user's key.
type handing struct {
	worker ng.Agent
	// owner is the orchestrator that has the worker, and empty for none.
	owner string
	leads []ng.Agent
	at    int
}

type handedMsg struct {
	result agent.HandResult
	err    error
}

// handWorker hands worker to the orchestrator to, or takes it back when to is empty.
func (c controls) handWorker(worker ng.Agent, to string) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		// It stands unless the use case asks.
		said := goAhead
		result, err := c.hand.Run(ctx, agent.HandInput{Worker: worker.Target, To: to, Ask: asker{send: c.send, said: &said}})
		if err != nil && ctx.Err() != nil && said == goAhead && c.left != nil {
			c.left.add([]ng.Diagnostic{worker.HandCancelled(to)})
		}
		return handedMsg{result: result, err: err}
	})
}

func (m model) handSelected() (model, tea.Cmd) {
	at, found := m.current()
	if !found {
		return m, nil
	}
	m.awaited = awaiting{}
	if refused := at.NotHanded(); refused != nil {
		m.note = note{text: oneLine(withFix(*refused))}
		return m, nil
	}
	open := handing{worker: at.Agent, owner: at.OwnerIn(m.workers)}
	open.leads = slices.DeleteFunc(m.leads(), func(lead ng.Agent) bool { return lead.Target == open.owner })
	if len(open.leads) == 0 && open.owner == "" && m.workersKnown {
		m.note = note{text: "There is no orchestrator to hand " + at.Named() + " to. N starts one."}
		return m, nil
	}
	m.handing = &open
	return m, nil
}

// leads is every orchestrator Docker lists.
func (m model) leads() []ng.Agent {
	var leads []ng.Agent
	for _, a := range m.listed {
		if ng.RoleOf(a.Kind) == ng.RoleOrchestrator {
			leads = append(leads, a.Agent)
		}
	}
	return leads
}

func (m model) handDialog(open handing) dialog {
	move := func(by int) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			moved := open
			moved.at = min(max(open.at+by, 0), max(len(open.leads)-1, 0))
			m.handing = &moved
			return m, nil
		}
	}
	hand := func(to, doing string) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			m.handing = nil
			m.note = note{text: doing, stays: true}
			return m, m.controls.handWorker(open.worker, to)
		}
	}
	var keys []dialogKey
	if len(open.leads) > 0 {
		to := open.leads[open.at].Target
		keys = append(keys,
			dialogKey{keys: []string{"up", "k"}, act: move(-1)}, dialogKey{keys: []string{"down", "j"}, act: move(1)},
			dialogKey{keys: []string{"enter"}, words: "hand over", act: hand(to, "Handing "+open.worker.Named()+" to "+to+"…")})
	}
	// While the hub does not say whose the worker is, the use case says why it cannot be taken back.
	if open.owner != "" || !m.workersKnown {
		keys = append(keys, dialogKey{keys: []string{"b"}, words: "take back", act: hand("", "Taking "+open.worker.Named()+" back…")})
	}
	closeBox := func(m model) (model, tea.Cmd) {
		m.handing = nil
		return m, nil
	}
	return dialog{title: "Hand over " + open.worker.Named(), lines: m.handLines(open), keys: keys, cancel: closeBox}
}

func (m model) handLines(open handing) [][]span {
	t := m.theme
	says := "It has no orchestrator."
	switch {
	case open.owner != "":
		says = "It is " + open.owner + "'s."
	case !m.workersKnown:
		says = "The hub does not say whose it is."
	}
	lines := t.indented([]string{says + " It keeps running, with its conversation."})
	if len(open.leads) == 0 {
		return lines
	}
	lines = append(lines, nil, []span{t.second("  Hand it to")})
	from := max(0, min(open.at-mostLeads/2, len(open.leads)-mostLeads))
	to := min(from+mostLeads, len(open.leads))
	for i, lead := range open.leads[from:to] {
		if from+i == open.at {
			lines = append(lines, []span{{text: "  › ", color: t.orange}, t.bold(lead.Target)})
			continue
		}
		lines = append(lines, []span{t.plain("    " + lead.Target)})
	}
	if hidden := outOfView(from, len(open.leads)-to); hidden != "" {
		lines = append(lines, []span{t.faint("   " + hidden)})
	}
	return lines
}

func (m model) handed(msg handedMsg) model {
	said := ""
	stopped, failed := ng.StoppedBy(msg.result.Diagnostics)
	switch {
	case msg.err != nil:
		said = oneLine(msg.err.Error())
	case failed:
		said = oneLine(withFix(stopped))
	case msg.result.Declined:
		said = "Nothing handed over."
	default:
		said = msg.result.Handover.Said(msg.result.Agent, msg.result.Actions)
	}
	m.note = note{text: said, stays: true}
	return m
}

// moveDialog is the question before a worker is taken from one orchestrator for another.
func (m model) moveDialog(asked askMsg) dialog {
	warning := asked.move.Handover.Warning(asked.move.Worker)
	return dialog{
		title: warning.Question, lines: m.theme.indented(warning.Lines), cancel: asked.say(keepIt),
		keys: []dialogKey{{keys: []string{"y"}, words: "hand over", act: asked.say(goAhead)}, {keys: []string{"n"}, words: "leave it", act: asked.say(keepIt)}},
	}
}

func (a asker) ConfirmHandWorker(ctx context.Context, question agent.HandQuestion) (bool, error) {
	return a.ask(ctx, askMsg{move: &question})
}
