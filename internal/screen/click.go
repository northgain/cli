package screen

import (
	"image"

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
	switch msg.(type) {
	case tea.MouseClickMsg:
		if _, open := m.dialog(); mouse.Button != tea.MouseLeft || open {
			return m, nil
		}
		if !m.takesInput() || !at.In(in) {
			return m.click(m.spotAt(at))
		}
		start := at.Sub(in.Min)
		m.selection = selection{from: start, to: start, active: true}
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

// click while attached does something only on a row: it leaves the session, then selects the row without attaching to it.
func (m model) click(on spot) (tea.Model, tea.Cmd) {
	if m.live != nil {
		if on.in != onRow {
			return m, nil
		}
		return m.leave().pick(on.row).readChange()
	}
	// As a key is, since a click meant for a session that just ended would otherwise start it again.
	if m.typing || on.in == nowhere {
		return m, nil
	}
	m.note = note{}
	switch on.in {
	case onRow:
		return m.choose(on.row)
	case onPanel:
		return m.jump(on.pane)
	case inSession:
		if at, found := m.current(); found {
			return m.enter(at)
		}
	case nowhere:
	}
	return m, nil
}

func arrowOf(wheel tea.MouseWheelMsg) (tea.KeyPressMsg, bool) {
	switch wheel.Button {
	case tea.MouseWheelUp:
		return tea.KeyPressMsg{Code: tea.KeyUp}, true
	case tea.MouseWheelDown:
		return tea.KeyPressMsg{Code: tea.KeyDown}, true
	}
	return tea.KeyPressMsg{}, false
}

// within keeps a drag past the session's edge selecting up to it.
func within(at image.Point, in image.Rectangle) image.Point {
	return image.Pt(min(max(at.X, in.Min.X), in.Max.X-1), min(max(at.Y, in.Min.Y), in.Max.Y-1))
}
