package screen

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

const (
	// approveDialogRest is how many lines the box of a request takes beside what the request would do: its border, its blank lines and its keys.
	approveDialogRest = 8
	// mostInstruction is how many characters of a first instruction the box shows, so it fits the smallest screen.
	mostInstruction = 300
)

// approving is the box of an orchestrator's requests that wait for the user, one at a time. They are those there as it opened, so none changes under the user's key.
type approving struct {
	waiting []ng.Approval
	at      int
}

type decidedMsg struct {
	allow  bool
	result agent.DecideResult
	err    error
}

// answer gives the request the user read their yes or no. Its box asked already.
func (c controls) answer(request ng.Approval, allow bool) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.decide.Run(ctx, agent.DecideInput{ID: request.Key, Allow: allow, Yes: true})
		c.cancelled(ctx, err, request.DecideCancelled())
		return decidedMsg{allow: allow, result: result, err: err}
	})
}

func (m model) approveSelected() (model, tea.Cmd) {
	at, found := m.current()
	if !found {
		return m, nil
	}
	waiting := ng.ApprovalsOf(at.Agent, m.approvals)
	if len(waiting) == 0 {
		m.note = note{text: at.Target + " asked nothing that waits for you."}
		return m, nil
	}
	m.approving = &approving{waiting: waiting}
	return m, nil
}

func (m model) approveDialog(open approving) dialog {
	request := open.waiting[open.at]
	move := func(by int) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			moved := open
			moved.at = min(max(open.at+by, 0), len(open.waiting)-1)
			m.approving = &moved
			return m, nil
		}
	}
	answer := func(allow bool) func(model) (model, tea.Cmd) {
		return func(m model) (model, tea.Cmd) {
			m.approving = nil
			m.note = note{text: "Answering " + request.Orchestrator + "…", stays: true}
			return m, m.controls.answer(request, allow)
		}
	}
	keys := []dialogKey{{keys: []string{"y"}, words: "let it", act: answer(true)}, {keys: []string{"n"}, words: "say no", act: answer(false)}}
	if count := len(open.waiting); count > 1 {
		keys = append(keys, dialogKey{keys: []string{"up", "k"}, act: move(-1)}, dialogKey{keys: []string{"down", "j"}, words: fmt.Sprintf("other (%d of %d)", open.at+1, count), act: move(1)})
	}
	closeBox := func(m model) (model, tea.Cmd) {
		m.approving = nil
		return m, nil
	}
	most := m.height - approveDialogRest
	warning := request.Warning(m.at, most/3, mostInstruction)
	return dialog{title: warning.Question, lines: m.theme.indented(approveLines(warning.Lines, most)), keys: keys, cancel: closeBox}
}

// approveLines says so when it leaves any out, since the user must not say yes to what they were not told of.
func approveLines(said []string, most int) []string {
	var lines []string
	for _, line := range said {
		lines = append(lines, wrap(line, dialogWidth-6)...)
	}
	if len(lines) > most {
		lines = append(lines[:most-1], "… ng ls --json gives the rest")
	}
	return lines
}

func (m model) decided(msg decidedMsg) model {
	said := msg.result.Said(msg.allow)
	stopped, failed := ng.StoppedBy(msg.result.Diagnostics)
	switch {
	case msg.err != nil:
		said = oneLine(msg.err.Error())
	case failed:
		said = oneLine(withFix(stopped))
	}
	m.note = note{text: said, stays: true}
	return m
}
