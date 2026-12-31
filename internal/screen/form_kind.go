package screen

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// kindState is where the form's kind stands: shown as the user left it, or picked from a ticket's children as a start that names no kind picks it.
type kindState int

const (
	// kindShown sends the kind shown: nothing typed is a ticket, so ng picks none.
	kindShown kindState = iota
	// kindReading is a ticket whose children are being read.
	kindReading
	// kindPicked is the kind picked from the ticket's children. It is only shown: the start picks it again, from the children as they are then.
	kindPicked
	// kindUnread is a ticket whose children could not be read, so a start that names no kind would be refused.
	kindUnread
	// kindRestarts is a ticket that has an agent, which starts again whatever its kind, so nothing is read.
	kindRestarts
	// kindChosen is a kind the user picked, which the form never changes for them.
	kindChosen
)

// formKind is the kind's state, the ticket it is about, and what it holds: the pick, or why there is none.
type formKind struct {
	state  kindState
	target string
	pick   ng.KindPick
	why    string
}

// kindPickedMsg is what reading a ticket's children for the form found.
type kindPickedMsg struct {
	target string
	result agent.PickKindResult
	err    error
}

// kindMsg says which kind a start picked, so its row moves to that kind's panel.
type kindMsg struct {
	target, kind string
}

func (c controls) readKind(target string) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.pickKind.Run(ctx, agent.PickKindInput{Target: target})
		return kindPickedMsg{target: target, result: result, err: err}
	})
}

// picksKind is whether the start picks the kind: the target is a ticket's, and the user picked no kind.
func (f startForm) picksKind() bool {
	_, ticket := ng.ParseTicket(f.target)
	return ticket && f.kind.state != kindChosen
}

// leftTarget reads the children of the ticket typed, once the cursor leaves it and at most once for each ticket, unless the user picked a kind.
func (m model) leftTarget(form startForm) (startForm, tea.Cmd) {
	if !form.picksKind() || form.kind.target == form.target {
		return form, nil
	}
	if m.listedAgent(form.target) {
		form.kind = formKind{state: kindRestarts, target: form.target}
		return form, nil
	}
	form.kind = formKind{state: kindReading, target: form.target}
	return form, m.controls.readKind(form.target)
}

// kindRead shows the kind picked for the ticket still typed, unless the user picked one meanwhile.
func (m model) kindRead(msg kindPickedMsg) model {
	if m.form == nil || m.form.kind.state != kindReading || m.form.kind.target != msg.target {
		return m
	}
	form := *m.form
	switch {
	case msg.err != nil:
		form.kind = formKind{state: kindUnread, target: msg.target, why: oneLine(msg.err.Error())}
	case msg.result.Pick == nil:
		why := "ng cannot pick the kind"
		if stopped, failed := ng.StoppedBy(msg.result.Diagnostics); failed {
			why = wording(stopped)
		}
		form.kind = formKind{state: kindUnread, target: msg.target, why: why}
	default:
		form.kind = formKind{state: kindPicked, target: msg.target, pick: *msg.result.Pick}
	}
	m.form = &form
	return m
}

// kindWords is what the form says beside the kind of the ticket typed, and is empty when it says nothing.
func (f startForm) kindWords() (words string, problem bool) {
	if !f.picksKind() || f.kind.target != f.target {
		return "", false
	}
	switch f.kind.state {
	case kindReading:
		return "Reading " + f.target + "'s child tickets…", false
	case kindPicked:
		article := "a"
		if f.kind.pick.Kind == ng.OrchestratorKind {
			article = "an"
		}
		return f.kind.pick.OpenChildren() + ", so " + article + " " + f.kind.pick.Kind + ".", false
	case kindUnread:
		return f.kind.why + ".", true
	case kindRestarts:
		return "Starts " + f.target + "'s agent again, whatever its kind.", false
	case kindShown, kindChosen:
	}
	return "", false
}

// kindPicked moves a start's row to the panel of the kind the start picked.
func (m model) kindPicked(msg kindMsg) model {
	s, found := m.startOf(msg.target)
	if !found {
		return m
	}
	s.agent.Kind = msg.kind
	return m.withStart(s)
}

// shownKind is the kind the form shows picked: the one picked from the ticket's children while it says why, or else the one the user left.
func (f startForm) shownKind() int {
	if words, _ := f.kindWords(); words != "" && f.kind.state == kindPicked {
		if at := slices.Index(f.choices.Kinds, f.kind.pick.Kind); at >= 0 {
			return at
		}
	}
	return f.kindAt
}
