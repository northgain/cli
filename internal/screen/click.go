package screen

import (
	"image"

	tea "charm.land/bubbletea/v2"
)

// area is the part of the screen a click lands in.
type area int

const (
	// nowhere is a bar, or the screen while it asks for room.
	nowhere area = iota
	inList
	inSession
)

// spot is what is under a cell: the list's panel and the row of the screen there, or the session's panel.
type spot struct {
	in   area
	pane pane
	// row is noRow on a panel's border, a heading, a blank line or empty space.
	row int
}

func (m model) spotAt(at image.Point) spot {
	if m.tooSmall() {
		return spot{row: noRow}
	}
	for p, panel := range m.listPanels() {
		if !at.In(panel.at) {
			continue
		}
		on := spot{in: inList, pane: pane(p), row: noRow}
		inside := panel.at.Inset(1)
		if line := panel.top + at.Y - inside.Min.Y; at.In(inside) && line < len(panel.block.rows) {
			on.row = panel.block.rows[line]
		}
		return on
	}
	if at.In(m.sessionPanel()) {
		return spot{in: inSession, row: noRow}
	}
	return spot{row: noRow}
}

// click on a row selects it, and on any other part of a list's panel focuses that panel, as the keys do; on the session's panel it does what enter does.
// While attached only a row does anything: it leaves the session, as ctrl-] does, and selects the row without attaching to it.
func (m model) click(on spot) (tea.Model, tea.Cmd) {
	if m.live != nil {
		if on.in != inList || on.row == noRow {
			return m, nil
		}
		m = m.leave()
		if on.row == m.index {
			return m.readChange()
		}
		return m.choose(on.row)
	}
	if on.in == nowhere {
		return m, nil
	}
	m.note = note{}
	switch {
	case on.in == inSession:
		if at, found := m.current(); found {
			return m.enter(at)
		}
	case on.row != noRow:
		return m.choose(on.row)
	default:
		return m.jump(on.pane)
	}
	return m, nil
}
