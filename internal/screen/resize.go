package screen

import (
	"image"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/ng"
)

// layouts is the sizes the user picked for the panels, and how far saving them for the next ng got.
type layouts struct {
	picked ng.ScreenLayout
	// saved is the sizes the file holds, as far as the screen knows, so quitting saves only sizes it does not.
	saved ng.ScreenLayout
	// saving is the sizes a save still running writes, or nil, so two saves never race to be the one left.
	saving *ng.ScreenLayout
	// failed means a save failed and the user was told, so no drag tries again and says the same.
	failed bool
}

// height is the height picked for the panel above or under Workers.
func (l *layouts) height(p pane) *int {
	if p == orchestratorsPane {
		return &l.picked.OrchestratorsHeight
	}
	return &l.picked.OthersHeight
}

type savedLayoutMsg struct{ err error }

type axis int

const (
	upright axis = iota
	across
)

// border is one a drag resizes the panels by: the upright one between the lists and the session,
// or one across, between a list panel and the panel under it.
type border struct {
	axis  axis
	above pane
}

// heights is the panel a border across resizes: the one above Workers that it ends, or the one under Workers that it starts,
// and which way that panel grows as the border goes down.
func (b border) heights() (resized pane, grows int) {
	if b.above == orchestratorsPane {
		return orchestratorsPane, 1
	}
	return othersPane, -1
}

// dragging is a drag on a border, from the cell pressed and the size its panel had there.
// It is a click on what spotAt found there until it changes a size.
type dragging struct {
	active  bool
	on      border
	from    image.Point
	size    int
	pressed spot
	resized bool
}

// borderAt is the border a cell is on.
func (m model) borderAt(at image.Point) (border, bool) {
	if m.tooSmall() {
		return border{}, false
	}
	if session := m.sessionPanel(); !session.Empty() && at.Y >= session.Min.Y && at.Y < session.Max.Y && onEdge(at.X, session.Min.X) {
		return border{axis: upright}, true
	}
	panels := m.listPanels()
	for p := range panes - 1 {
		upper := panels[p].at
		if at.X >= upper.Min.X && at.X < upper.Max.X && onEdge(at.Y, upper.Max.Y) {
			return border{axis: across, above: p}, true
		}
	}
	return border{}, false
}

// onEdge is whether a cell's place is on the border where a panel ends and the next begins:
// a border is the edges of the panels on both its sides.
func onEdge(at, next int) bool { return at == next-1 || at == next }

// startDrag keeps the size on screen now, so the drag moves the border from where it is drawn, whatever size was picked.
func (m model) startDrag(on border, at image.Point) model {
	size := m.listsWidth()
	if on.axis == across {
		resized, _ := on.heights()
		size = m.listPanels()[resized].at.Dy()
	}
	m.dragging = dragging{active: true, on: on, from: at, size: size, pressed: m.spotAt(at)}
	// One whose release a dialog took would copy when this drag ends.
	m.selection = selection{}
	return m
}

// dragTo sets the size the pointer has dragged the border to, only when it differs from the size on screen,
// so a press that slips without changing a size is still a click.
func (m model) dragTo(at image.Point) model {
	d := &m.dragging
	// A session that opened in a window too narrow for the lists beside it takes the lists and their borders away mid-drag.
	if m.listsArea().Empty() {
		return m
	}
	switch d.on.axis {
	case upright:
		width := m.fitListsWidth(d.size + at.X - d.from.X)
		if width == m.listsWidth() {
			return m
		}
		m.layouts.picked.ListsWidth = width
	case across:
		resized, grows := d.on.heights()
		panels := m.listPanels()
		height := fitListHeight(resized, d.size+grows*(at.Y-d.from.Y), m.listsArea().Dy(), panels[orchestratorsPane].at.Dy())
		if height == panels[resized].at.Dy() {
			return m
		}
		*m.layouts.height(resized) = height
	}
	d.resized = true
	return m
}

// endDrag ends a drag at its release, and does what a click on the cell pressed does when it changed no size.
func (m model) endDrag() (tea.Model, tea.Cmd) {
	pressed, resized := m.dragging.pressed, m.dragging.resized
	m, save := m.dropDrag()
	if !resized {
		return m.click(pressed)
	}
	return m, save
}

// dropDrag ends a drag without its click, as when a dialog took its release.
// The harness's terminal takes the size the drag left only now, and the sizes picked are saved.
func (m model) dropDrag() (model, tea.Cmd) {
	resized := m.dragging.resized
	m.dragging = dragging{}
	if !resized {
		return m, nil
	}
	m.fitSession()
	return m.saveLayout()
}

// saveLayout saves the sizes picked unless the file holds them, a save is running, or one failed already.
func (m model) saveLayout() (model, tea.Cmd) {
	if m.layouts.saving != nil || m.layouts.failed || m.layouts.picked == m.layouts.saved {
		return m, nil
	}
	picked := m.layouts.picked
	m.layouts.saving = &picked
	return m, m.saveSizes(picked)
}

// savedLayout saves once more when the sizes changed while a save that worked ran.
func (m model) savedLayout(msg savedLayoutMsg) (tea.Model, tea.Cmd) {
	sent := m.layouts.saving
	m.layouts.saving = nil
	if msg.err != nil {
		m.note, m.layouts.failed = note{text: notSaved(msg.err), stays: true}, true
		return m, nil
	}
	if sent != nil {
		m.layouts.saved = *sent
	}
	return m.saveLayout()
}

// notSaved says why the sizes picked were not saved, on the bottom bar and after the screen alike.
func notSaved(err error) string { return "Not saved: " + oneLine(err.Error()) }

// unsaved is the sizes picked that the file may not hold, when the screen ends before their save did. After a failed save there are none, since the user was told.
func (m model) unsaved() (ng.ScreenLayout, bool) {
	return m.layouts.picked, !m.layouts.failed && m.layouts.picked != m.layouts.saved
}
