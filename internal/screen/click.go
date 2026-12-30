package screen

import (
	"image"
	"time"

	tea "charm.land/bubbletea/v2"
)

type area int

const (
	// nowhere is a bar, a window too small to draw in, or the lists while a session fills the window.
	nowhere area = iota
	// onPanel is a list's border, title, heading, blank line or empty space.
	onPanel
	onRow
	inSession
)

// spot is what a cell shows. Its pane is set only on a list, and its row only on a row.
type spot struct {
	in   area
	pane pane
	row  int
}

func (m model) spotAt(at image.Point) spot {
	if m.tooSmall() {
		return spot{}
	}
	for p, panel := range m.listPanels() {
		if !at.In(panel.at) {
			continue
		}
		inside := panel.inside()
		if line := panel.top + at.Y - inside.Min.Y; at.In(inside) && line < len(panel.block.rows) && panel.block.rows[line] != noRow {
			return spot{in: onRow, pane: pane(p), row: panel.block.rows[line]}
		}
		return spot{in: onPanel, pane: pane(p)}
	}
	if at.In(m.sessionPanel()) {
		return spot{in: inSession}
	}
	return spot{}
}

// mouse selects text in the live session, and copies it when the button is let go somewhere other than where it went down.
// A left click anywhere else is the screen's, unless a dialog is open.
func (m model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	in := m.sessionArea()
	mouse := msg.Mouse()
	at := image.Pt(mouse.X, mouse.Y)
	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		return m.wheel(msg, at)
	case tea.MouseClickMsg:
		if _, open := m.dialog(); mouse.Button != tea.MouseLeft || open {
			return m, nil
		}
		if m.live == nil || m.tooSmall() || !at.In(in) {
			return m.click(m.spotAt(at))
		}
		start := at.Sub(in.Min)
		m.browsing, m.selection = false, selection{from: start, to: start, active: true}
	case tea.MouseMotionMsg:
		if m.selection.active {
			m.selection.to = within(at, in).Sub(in.Min)
		}
	case tea.MouseReleaseMsg:
		chosen := m.selection
		chosen.to = within(at, in).Sub(in.Min)
		m.selection = selection{}
		if !chosen.active || m.live == nil || chosen.from == chosen.to {
			return m, nil
		}
		if text := m.live.text(chosen); text != "" {
			return m, m.transfers.copyOut(text)
		}
	}
	return m, nil
}

// wheel scrolls what is under the pointer: the live session's history, or a list, whose selection stays where it is.
func (m model) wheel(turn tea.MouseWheelMsg, at image.Point) (tea.Model, tea.Cmd) {
	if in := m.sessionArea(); m.live != nil && !m.tooSmall() && at.In(in) {
		turn.X, turn.Y = turn.X-in.Min.X, turn.Y-in.Min.Y
		return m.input(turn)
	}
	on := m.spotAt(at)
	if on.in != onPanel && on.in != onRow {
		return m, nil
	}
	switch turn.Button {
	case tea.MouseWheelUp:
		return m.scroll(on.pane, -1), nil
	case tea.MouseWheelDown:
		return m.scroll(on.pane, 1), nil
	}
	return m, nil
}

// click on a list gives it the keys, and leaves any live session showing until enter picks another agent.
func (m model) click(on spot) (tea.Model, tea.Cmd) {
	// As a key is, since a click meant for a session that just ended would otherwise start it again.
	if m.typing || on.in == nowhere {
		return m, nil
	}
	m.note = note{}
	switch on.in {
	case onRow:
		m.browsing = m.live != nil
		return m.clickRow(on.row)
	case onPanel:
		m.browsing, m.clicked = m.live != nil, clicked{}
		return m.jump(on.pane)
	case inSession:
		if m.live != nil {
			m.browsing = false
			return m, nil
		}
		if at, found := m.current(); found {
			return m.enter(at)
		}
	case nowhere:
	}
	return m, nil
}

// clicked is the agent a click selected. A second click on it is a double-click until doubleClickOverMsg with its number comes.
type clicked struct {
	target string
	number int
	open   bool
}

type doubleClickOverMsg struct{ number int }

const doubleClick = 500 * time.Millisecond

// clickRow selects the row, and a double-click on it does what enter does.
func (m model) clickRow(row int) (tea.Model, tea.Cmd) {
	at := m.rows[row]
	if m.clicked.open && m.clicked.target == at.Target {
		m.clicked = clicked{}
		if row != m.index {
			m = m.pick(row)
		}
		return m.enter(at)
	}
	m.clicked = clicked{target: at.Target, number: m.clicked.number + 1, open: true}
	over := doubleClickOverMsg{number: m.clicked.number}
	next, read := m.choose(row)
	return next, tea.Batch(read, tea.Tick(doubleClick, func(time.Time) tea.Msg { return over }))
}

// within keeps a drag past the session's edge selecting up to it.
func within(at image.Point, in image.Rectangle) image.Point {
	return image.Pt(min(max(at.X, in.Min.X), in.Max.X-1), min(max(at.Y, in.Min.Y), in.Max.Y-1))
}
