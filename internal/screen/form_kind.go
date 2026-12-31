package screen

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// kindState is where the form's kind stands: as the user left it, or picked from a ticket's children as a start that names no kind picks it.
type kindState int

const (
	// kindUnread is a ticket whose children are not read yet, so the start picks the kind as it begins.
	kindUnread kindState = iota
	kindReading
	// kindPicked is only shown: the start picks the kind again, from the children as they are then.
	kindPicked
	// kindFailed is a ticket whose children could not be read, which a start that names no kind refuses.
	kindFailed
	// kindRestarts is a ticket that has an agent, which starts again whatever its kind, so nothing is read.
	kindRestarts
	// kindChosen is a kind the user picked, which the form never changes for them.
	kindChosen
)

// kindPick is the kind's state, the ticket it is about, and what it holds: the pick, or why there is none.
type kindPick struct {
	state  kindState
	target string
	pick   ng.KindPick
	why    string
	// final is a failure that reading again cannot mend, such as a prefix no tracker file defines.
	final bool
}

// kindReadMsg is what reading a ticket's children for the form found.
type kindReadMsg struct {
	target string
	result agent.PickKindResult
	err    error
}

// startKindMsg says which kind a start picked, so its row moves to that kind's panel.
type startKindMsg struct {
	target, kind string
}

func (c controls) readKind(target string) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.pickKind.Run(ctx, agent.PickKindInput{Target: target})
		return kindReadMsg{target: target, result: result, err: err}
	})
}

// picksKind is whether the start picks the kind: the target is a ticket's, and the user picked no kind.
func (f startForm) picksKind() bool {
	_, ticket := ng.ParseTicket(f.target)
	return ticket && f.pick.state != kindChosen
}

// pickFor is where the kind of the ticket typed stands, whatever an older read said of another.
func (f startForm) pickFor() kindPick {
	if f.pick.target != f.target {
		return kindPick{target: f.target}
	}
	return f.pick
}

// leftTarget reads the children of the ticket typed once the cursor leaves it, unless the user picked a kind, or they are read or being read.
// A read that failed and may pass now, as once offline, is tried again.
func (m model) leftTarget(form startForm) (startForm, tea.Cmd) {
	if !form.picksKind() {
		return form, nil
	}
	switch pick := form.pickFor(); pick.state {
	case kindReading, kindPicked, kindRestarts, kindChosen:
		return form, nil
	case kindFailed:
		if pick.final {
			return form, nil
		}
	case kindUnread:
	}
	if m.listedAgent(form.target) {
		form.pick = kindPick{state: kindRestarts, target: form.target}
		return form, nil
	}
	form.pick = kindPick{state: kindReading, target: form.target}
	return form, m.controls.readKind(form.target)
}

// kindRead shows the kind picked for the ticket still typed, unless the user picked one meanwhile.
func (m model) kindRead(msg kindReadMsg) model {
	if m.form == nil || m.form.pick.state != kindReading || m.form.pick.target != msg.target {
		return m
	}
	form := *m.form
	switch {
	case msg.err != nil:
		form.pick = kindPick{state: kindFailed, target: msg.target, why: oneLine(msg.err.Error())}
	case msg.result.Pick == nil:
		pick := kindPick{state: kindFailed, target: msg.target, why: "ng cannot pick the kind"}
		if stopped, failed := ng.StoppedBy(msg.result.Diagnostics); failed {
			pick.why, pick.final = wording(stopped), stopped.Reason == ng.ReasonUnusable
		}
		form.pick = pick
	default:
		form.pick = kindPick{state: kindPicked, target: msg.target, pick: *msg.result.Pick}
	}
	m.form = &form
	return m
}

// kindWords is what the form says under the kind while the start picks it, and is empty when the user picked it.
func (f startForm) kindWords() (words string, problem bool) {
	if !f.picksKind() {
		return "", false
	}
	pick := f.pickFor()
	switch pick.state {
	case kindUnread:
		return "Picked from " + f.target + "'s child tickets as it starts.", false
	case kindReading:
		return "Reading " + f.target + "'s child tickets…", false
	case kindPicked:
		return pick.pick.OpenChildren() + ", so " + pick.pick.WithArticle() + ".", false
	case kindFailed:
		return pick.why + ".", true
	case kindRestarts:
		return "Starts " + f.target + "'s agent again, whatever its kind.", false
	case kindChosen:
	}
	return "", false
}

// shownKind is where the kind the form marks is among the kinds: the one picked from the ticket's children, -1 while the start is yet to pick it, or the one the user left.
func (f startForm) shownKind() int {
	if !f.picksKind() {
		return f.kindAt
	}
	if pick := f.pickFor(); pick.state == kindPicked {
		return slices.Index(f.choices.Kinds, pick.pick.Kind)
	}
	return -1
}

// rowKind is the kind a start's row shows until the start says which it picked: the kind marked, or a worker's, which a ticket with no open children gets.
func (f startForm) rowKind() string {
	if at := f.shownKind(); at >= 0 {
		return f.choices.Kinds[at]
	}
	return ng.WorkerKind
}

// moveToKind moves a start's row to the panel of the kind the start picked.
func (m model) moveToKind(msg startKindMsg) model {
	s, found := m.startOf(msg.target)
	if !found {
		return m
	}
	s.agent.Kind = msg.kind
	return m.withStart(s)
}
