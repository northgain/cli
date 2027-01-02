package screen

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// mostLeads is how many orchestrators the box lists at once, so it fits the smallest screen.
const mostLeads = 6

// handing is the box that hands a worker over. Its orchestrators are those there as it opened, so none moves under the user's key.
type handing struct {
	worker ng.Agent
	owner  string
	leads  []ng.Agent
	at     int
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
		if said == goAhead {
			c.cancelled(ctx, err, worker.HandCancelled(to))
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
	open := m.handingOf(at.Agent)
	if !open.offers() {
		m.note = note{text: "There is no orchestrator to hand " + at.Named() + " to. N starts one."}
		return m, nil
	}
	m.handing = &open
	return m, nil
}

func (m model) handingOf(worker ng.Agent) handing {
	open := handing{worker: worker, owner: worker.OwnerIn(m.workers)}
	for _, a := range m.listed {
		if ng.RoleOf(a.Kind) == ng.RoleOrchestrator && a.Target != open.owner {
			open.leads = append(open.leads, a.Agent)
		}
	}
	return open
}

// offers reports whether there is anyone to hand the worker to, or to take it back from.
func (h handing) offers() bool {
	return h.worker.NotHanded() == nil && (len(h.leads) > 0 || h.owner != "")
}

// movedIn is the place by from at in a list of count, kept inside it.
func movedIn(at, by, count int) int { return max(min(at+by, count-1), 0) }

func (m model) handDialog(open handing) dialog {
	move := func(by int) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			moved := open
			moved.at = movedIn(open.at, by, len(open.leads))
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
	if msg.err == nil && !msg.result.Failed() {
		said = msg.result.Said()
	}
	m.note = outcome(msg.err, msg.result.Diagnostics, said)
	return m
}

func moveDialog(question agent.HandQuestion) askDialog {
	return func(m model, asked askMsg) dialog {
		warning := question.Handover.Warning(question.Worker)
		return dialog{
			title: warning.Question, lines: m.theme.indented(warning.Lines), cancel: asked.say(keepIt),
			keys: []dialogKey{{keys: []string{"y"}, words: "hand over", act: asked.say(goAhead)}, {keys: []string{"n"}, words: "leave it", act: asked.say(keepIt)}},
		}
	}
}

func (a asker) ConfirmHandWorker(ctx context.Context, question agent.HandQuestion) (bool, error) {
	return a.ask(ctx, moveDialog(question))
}
