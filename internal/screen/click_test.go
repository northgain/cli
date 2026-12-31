package screen

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestSpotAt_IsThePanelAndRowUnderACell(t *testing.T) {
	narrow := shown(t, 80, 24, someAgents(t)...)
	beside := shown(t, 140, 42, someAgents(t)...)
	scrolled := shown(t, 80, 24, manyWorking(30)...)
	scrolled.index, scrolled.selected = 25, "agent-25"
	attachedNarrow := narrow
	attachedNarrow.live = &liveSession{}
	tests := []struct {
		name string
		m    model
		at   image.Point
		in   area
		pane pane
		// row is the target of the row clicked, or empty for none.
		row string
	}{
		{name: "the top bar is no panel", m: narrow, at: image.Pt(5, 0)},
		{name: "the bottom bar is no panel", m: narrow, at: image.Pt(5, 23)},
		{name: "a row", m: narrow, at: image.Pt(10, 6), in: onRow, pane: workersPane, row: "ng-125"},
		{name: "the question under a row is its row", m: narrow, at: image.Pt(10, 9), in: onRow, pane: workersPane, row: "ng-94"},
		{name: "a group's heading is only its panel", m: narrow, at: image.Pt(10, 5), in: onPanel, pane: workersPane},
		{name: "a panel's title", m: narrow, at: image.Pt(5, 4), in: onPanel, pane: workersPane},
		{name: "a panel's border beside a row", m: narrow, at: image.Pt(0, 6), in: onPanel, pane: workersPane},
		{name: "a panel's empty space", m: narrow, at: image.Pt(10, 15), in: onPanel, pane: workersPane},
		{name: "a row of the lower panel", m: narrow, at: image.Pt(10, 21), in: onRow, pane: othersPane, row: "ui-ideas"},
		{name: "the lower panel's title", m: narrow, at: image.Pt(5, 19), in: onPanel, pane: othersPane},
		{name: "a row beside the session", m: beside, at: image.Pt(10, 6), in: onRow, pane: workersPane, row: "ng-125"},
		{name: "each line of a wrapped question is its row", m: beside, at: image.Pt(10, 10), in: onRow, pane: workersPane, row: "ng-94"},
		{name: "the blank line between groups is only its panel", m: beside, at: image.Pt(10, 11), in: onPanel, pane: workersPane},
		{name: "a row under the blank line between groups", m: beside, at: image.Pt(10, 13), in: onRow, pane: workersPane, row: "api-42"},
		{name: "a row of the lower panel beside the session", m: beside, at: image.Pt(10, 38), in: onRow, pane: othersPane, row: "standards"},
		{name: "the lists' right border", m: beside, at: image.Pt(sideWidth-1, 6), in: onPanel, pane: workersPane},
		{name: "the session's border", m: beside, at: image.Pt(sideWidth, 3), in: inSession},
		{name: "inside the session's panel", m: beside, at: image.Pt(80, 20), in: inSession},
		{name: "the first row of a scrolled list", m: scrolled, at: image.Pt(10, 5), in: onRow, pane: workersPane, row: "agent-12"},
		{name: "the last row of a scrolled list", m: scrolled, at: image.Pt(10, 18), in: onRow, pane: workersPane, row: "agent-25"},
		{name: "the lists while a session fills a narrow window", m: attachedNarrow, at: image.Pt(10, 3)},
		{name: "a window too small to draw in", m: shown(t, 60, 20, someAgents(t)...), at: image.Pt(10, 3)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.m.spotAt(tt.at)

			row := ""
			if got.in == onRow {
				row = tt.m.rows[got.row].Target
			}
			if got.in != tt.in || got.pane != tt.pane || row != tt.row {
				t.Errorf("the cell is in %d, panel %d, row %q; want in %d, panel %d, row %q", got.in, got.pane, row, tt.in, tt.pane, tt.row)
			}
		})
	}
}

func TestClick_SelectsTheRowOrFocusesThePanelAsTheKeysDo(t *testing.T) {
	tests := []struct {
		name   string
		clicks []image.Point
		want   string
	}{
		{name: "a row is selected", clicks: []image.Point{{10, 8}}, want: "ng-94"},
		{name: "the line under a row selects it", clicks: []image.Point{{10, 10}}, want: "ng-94"},
		{name: "the selected row again stays", clicks: []image.Point{{10, 6}}, want: "ng-125"},
		{name: "the other panel's title goes to its first agent", clicks: []image.Point{{5, 37}}, want: "standards"},
		{name: "a panel's empty space goes back to the agent it had", clicks: []image.Point{{10, 7}, {5, 37}, {10, 23}}, want: "ng-135"},
		{name: "a group's heading in the panel it is in stays", clicks: []image.Point{{10, 7}, {10, 12}}, want: "ng-135"},
		{name: "the bars select nothing", clicks: []image.Point{{10, 0}, {10, 41}}, want: "ng-125"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, 140, 42, someAgents(t)...)

			for _, at := range tt.clicks {
				m = click(t, m, at)
			}

			if m.selected != tt.want || m.live != nil || m.note.text != "" {
				t.Errorf("%s is selected, attached %t, the note %q; want %s, not attached and no note", m.selected, m.live != nil, m.note.text, tt.want)
			}
		})
	}
}

func TestClick_OnlyTheLeftButtonSelects(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)

	m, _ = update(t, m, tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseRight})

	if m.selected != "ng-125" {
		t.Errorf("a right click selected %s", m.selected)
	}
}

func TestMouse_DoesNothingUnderADialog(t *testing.T) {
	m := press(t, shown(t, 80, 24, manyWorking(30)...), "?")

	m = click(t, m, rowOf(t, m, "agent-05"))
	m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})

	if m.selected != "agent-00" || m.scrolls[workersPane].wheeled || !m.help {
		t.Errorf("under the help a click selected %s, the wheel scrolled %t, and the help is open %t; want nothing done", m.selected, m.scrolls[workersPane].wheeled, m.help)
	}
}

func TestClick_AnOlderClicksTimeDoesNotEndTheNextDoubleClick(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	m = click(t, click(t, m, rowOf(t, m, "ng-135")), rowOf(t, m, "ng-135"))
	first := doubleClickOverMsg{number: m.clicked.number}

	m = click(t, m, rowOf(t, m, "ng-94"))
	m, _ = update(t, m, first)
	m = click(t, m, rowOf(t, m, "ng-94"))

	if got := m.bottomBar(); !strings.Contains(got, "no session opens for ng-94 in this test") {
		t.Errorf("the bottom bar says %q, want the double-click on ng-94 to attach", got)
	}
}

func TestClick_TheSessionPanelAttachesAsEnterDoes(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)

	m = click(t, m, image.Pt(80, 20))

	if got := m.bottomBar(); !strings.Contains(got, "no session opens for ng-125 in this test") {
		t.Errorf("the bottom bar says %q, want the attach to ng-125 tried", got)
	}
}

func TestClick_TheSessionPanelStartsAStoppedAgentAsEnterDoes(t *testing.T) {
	stopped := agenttest.Container("scratch", ng.ContainerStopped)
	m, _ := controlled(t, &agenttest.Docker{Container: ng.ContainerStopped, Labels: stopped.Labels}, agenttest.Keychain{"fake.acme": "tok-s3cret"})
	m, _ = update(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentStopped})))
	m = press(t, m, "j")

	m, start := update(t, m, tea.MouseClickMsg{X: 80, Y: 20, Button: tea.MouseLeft})

	if got := text(m); start == nil || !strings.Contains(got, "◌ scratch") || !strings.Contains(got, "Starting…") {
		t.Errorf("a click on the session panel did not start the stopped agent:\n%s", got)
	}
}

func TestClick_DoesNothingUntilTheUserPausesAfterASessionEnded(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, someAgents(t)...), "")
	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})

	m = click(t, m, rowOf(t, m, "ng-94"))
	if m.selected != "ng-125" {
		t.Errorf("a click as the session ended selected %s", m.selected)
	}
	m, _ = update(t, m, settledMsg{typed: m.typed})
	if m = click(t, m, rowOf(t, m, "ng-94")); m.selected != "ng-94" {
		t.Errorf("%s is selected once the user paused, want ng-94", m.selected)
	}
}

func TestClick_ADoubleClickOnARowDoesWhatEnterDoes(t *testing.T) {
	tests := []struct {
		name     string
		lapsed   bool
		keys     string
		attaches bool
	}{
		{name: "two clicks in time attach", attaches: true},
		{name: "two clicks too far apart only select", lapsed: true},
		{name: "a key that moves the selection between them makes the second click only select", keys: "j"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, 140, 42, someAgents(t)...)

			m = click(t, m, rowOf(t, m, "ng-135"))
			if tt.lapsed {
				m, _ = update(t, m, doubleClickOverMsg{number: m.clicked.number})
			}
			m = click(t, press(t, m, tt.keys), rowOf(t, m, "ng-135"))

			if tried := strings.Contains(m.bottomBar(), "no session opens for ng-135 in this test"); tried != tt.attaches || m.selected != "ng-135" {
				t.Errorf("%s is selected, and the attach was tried: %t; want ng-135, and tried: %t", m.selected, tried, tt.attaches)
			}
		})
	}
}

func TestClick_ARowWhileAttachedGivesTheListTheKeysAndKeepsTheSessionShowing(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("beta", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "marmalade")

	m = press(t, click(t, m, rowOf(t, m, "beta")), "?")

	if m.live == nil || m.live.agent.Target != "alpha" || m.selected != "beta" || !m.help {
		t.Errorf("attached %t, %s selected, help open %t; want alpha still showing, beta selected and the keys the list's", m.live != nil, m.selected, m.help)
	}
}

func TestClick_APanelTitleWhileAttachedGivesTheListTheKeys(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

	m = click(t, m, image.Pt(5, 1))

	if m.live == nil || !m.browsing || !strings.Contains(text(m), "N new") {
		t.Errorf("attached %t, the list has the keys %t; want the session showing, the list's keys and their hints:\n%s", m.live != nil, m.browsing, text(m))
	}
}

func TestClick_TheSessionShowingTakesTheKeysBack(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m = click(t, m, image.Pt(5, 1))

	m = click(t, m, m.sessionArea().Min)

	if m.live == nil || m.browsing {
		t.Errorf("attached %t, the list has the keys %t; want the session to have them", m.live != nil, m.browsing)
	}
}

func TestPress_CtrlBracketBesideTheListGivesItTheKeysAndKeepsTheSessionShowing(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	m = press(t, m, "?")

	if m.live == nil || !m.help {
		t.Errorf("attached %t, help open %t; want the session showing and the keys the list's", m.live != nil, m.help)
	}
}

func TestPress_EnterOnTheAgentShowingGivesItTheKeysBack(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	shows := m.live
	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.live != shows || m.browsing {
		t.Errorf("the same session shows %t, the list has the keys %t; want the same session to have them", m.live == shows, m.browsing)
	}
}

func TestPress_EnterOnAnotherAgentEndsTheAttachAndAttachesToIt(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("beta", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "marmalade")
	m.openSession = sized(t, 140, 42).openSession
	m = click(t, m, rowOf(t, m, "beta"))

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.live != nil || !strings.Contains(m.bottomBar(), "no session opens for beta in this test") {
		t.Errorf("attached %t, the bottom bar says %q; want alpha's attach ended and beta's tried", m.live != nil, m.bottomBar())
	}
}

func TestUpdate_ANarrowerWindowEndsASessionTheListHasTheKeysOf(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})

	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})

	if m.live != nil || m.browsing {
		t.Error("a session no one can see is still attached")
	}
}

func TestUpdate_ASessionThatEndsWhileTheListHasTheKeysDoesNotHoldThem(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("beta", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "marmalade")
	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})

	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})
	m = press(t, m, "j")

	if m.selected != "beta" {
		t.Errorf("%s is selected, want beta: the list was not being typed to the session", m.selected)
	}
}

func TestWheel_ScrollsTheListUnderThePointerAndLeavesTheSelection(t *testing.T) {
	m := shown(t, 80, 24, manyWorking(30)...)

	if m = turnWheel(t, m, tea.MouseWheelUp, 1); rowAt(m, underHeading(m)) != "agent-00" {
		t.Errorf("the wheel scrolled past the top: %q is on the first row", rowAt(m, underHeading(m)))
	}
	if m = turnWheel(t, m, tea.MouseWheelDown, 3); rowAt(m, topOf(m, workersPane)) != "agent-02" || m.selected != "agent-00" {
		t.Errorf("%q is at the top and %s selected; want agent-02 at the top and agent-00 still selected", rowAt(m, topOf(m, workersPane)), m.selected)
	}
	if m = turnWheel(t, m, tea.MouseWheelDown, 40); rowAt(m, bottomOf(m, workersPane)) != "agent-29" {
		t.Errorf("%q is at the bottom, want the last agent", rowAt(m, bottomOf(m, workersPane)))
	}
	if m = press(t, m, "j"); rowAt(m, underHeading(m)) != "agent-00" {
		t.Errorf("the list did not go back to the selection when it moved: %q is on the first row", rowAt(m, underHeading(m)))
	}
}

func TestClick_ARowInViewKeepsTheListWhereTheWheelLeftIt(t *testing.T) {
	m := turnWheel(t, shown(t, 80, 24, manyWorking(30)...), tea.MouseWheelDown, 3)

	m = click(t, m, rowOf(t, m, "agent-10"))

	if m.selected != "agent-10" || rowAt(m, topOf(m, workersPane)) != "agent-02" {
		t.Errorf("%s is selected and %q is at the top; want agent-10 selected and the list not moved", m.selected, rowAt(m, topOf(m, workersPane)))
	}
}

func TestUpdate_ASelectionMovedOutOfViewByTheListBringsItBack(t *testing.T) {
	agents := manyWorking(30)
	m := turnWheel(t, shown(t, 80, 24, agents...), tea.MouseWheelDown, 20)

	m, _ = update(t, m, list(agents[1:]...))

	if m.selected != "agent-01" || rowAt(m, underHeading(m)) != "agent-01" {
		t.Errorf("%s is selected and %q is on the first row; want agent-01 selected and in view", m.selected, rowAt(m, underHeading(m)))
	}
}

func TestWheel_OverTheSessionDoesNothingWhileTheListHasTheKeys(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	at := m.sessionArea().Min

	m, _ = update(t, m, tea.MouseWheelMsg{X: at.X, Y: at.Y, Button: tea.MouseWheelUp})

	if m.live.scrolled {
		t.Error("the wheel scrolled a session that does not have the keys")
	}
}

func turnWheel(t *testing.T, m model, button tea.MouseButton, times int) model {
	t.Helper()
	for range times {
		m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 5, Button: button})
	}
	return m
}

func rowAt(m model, at image.Point) string {
	if on := m.spotAt(at); on.in == onRow {
		return m.rows[on.row].Target
	}
	return ""
}

func TestView_TakesTheMouseInTheListToo(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)

	if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("the mouse mode is %v, want cell motion", got)
	}
}

func click(t *testing.T, m model, at image.Point) model {
	t.Helper()
	m, _ = update(t, m, tea.MouseClickMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseReleaseMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})
	return m
}

func TestEmptyPanel_TakesTheFocusAndNothingIsSelected(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		to            func(t *testing.T, m model) model
	}{
		{name: "a click on its title", width: 140, height: 42, to: func(t *testing.T, m model) model {
			t.Helper()
			return click(t, m, panelAt(t, m, othersPane))
		}},
		{name: "its key", width: 140, height: 42, to: func(t *testing.T, m model) model {
			t.Helper()
			return press(t, m, "2")
		}},
		{name: "its key in a window with no room for the session", width: 80, height: 24, to: func(t *testing.T, m model) model {
			t.Helper()
			return press(t, m, "2")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, tt.width, tt.height, manyWorking(3)...)

			m = tt.to(t, m)

			if _, found := m.current(); found || m.focus != othersPane {
				t.Errorf("an agent is selected: %t, and %d has the focus; want none, and Other agents", found, m.focus)
			}
			if strings.Contains(text(m), "▸") || !strings.Contains(m.bottomBar(), "0-2") {
				t.Errorf("the screen shows a selection, or the bottom bar does not say how to leave the panel:\n%s", text(m))
			}
		})
	}
}

func TestEmptyPanel_SaysItIsEmptyInTheSessionPanel(t *testing.T) {
	m := press(t, shown(t, 140, 42, manyWorking(3)...), "2")

	if !strings.Contains(text(m), "No other agents.") {
		t.Errorf("the session panel does not say Other agents is empty:\n%s", text(m))
	}
}

func TestEmptyPanel_KeysThatActOnTheSelectionDoNothing(t *testing.T) {
	for _, key := range []string{"j", "k", "enter", "S", "X"} {
		t.Run(key, func(t *testing.T) {
			m := press(t, shown(t, 140, 42, manyWorking(3)...), "2")

			m = press(t, m, key)

			if _, found := m.current(); found || m.focus != othersPane || m.note.text != "" {
				t.Errorf("%s acted in the empty panel: selected %t, the focus is on %d, and the note says %q", key, found, m.focus, m.note.text)
			}
		})
	}
}

func TestEmptyPanel_GoingBackSelectsTheAgentSelectedThere(t *testing.T) {
	m := press(t, press(t, shown(t, 140, 42, manyWorking(3)...), "j"), "2")

	m = press(t, m, "1")

	if at, _ := m.current(); at.Target != "agent-01" {
		t.Errorf("%s is selected after 1, want agent-01, the worker selected before", at.Target)
	}
}

func TestEmptyPanel_KeepsTheOtherListWhereTheSelectionHadIt(t *testing.T) {
	m := shown(t, 80, 24, manyWorking(30)...)
	for range 25 {
		m = press(t, m, "j")
	}
	before := rowAt(m, underHeading(m))

	m = press(t, m, "2")

	if after := rowAt(m, underHeading(m)); after != before {
		t.Errorf("%q is on the first row, want %q: the list moved when the focus left it", after, before)
	}
}

func TestUpdate_AnAgentInTheEmptyPanelThatHasTheFocusIsSelected(t *testing.T) {
	workers := manyWorking(2)
	m := press(t, shown(t, 140, 42, workers...), "2")

	m, _ = update(t, m, list(append(workers, listed("standards", "griller", ng.Repo{}, ng.Activity{State: ng.AgentWaiting}))...))

	if at, found := m.current(); !found || at.Target != "standards" {
		t.Errorf("%s is selected, found: %t; want standards", at.Target, found)
	}
}

func TestUpdate_TheSelectionGoneWhileAnEmptyPanelHasTheFocusLeavesTheFocusThere(t *testing.T) {
	workers := manyWorking(3)
	m := press(t, press(t, press(t, shown(t, 140, 42, workers...), "j"), "j"), "2")

	m, _ = update(t, m, list(workers[:2]...))

	if _, found := m.current(); found || m.focus != othersPane {
		t.Errorf("an agent is selected: %t, and %d has the focus; want none, and Other agents", found, m.focus)
	}
	if m = press(t, m, "1"); m.selected != "agent-01" {
		t.Errorf("%s is selected after 1, want agent-01, the neighbour of the agent that went", m.selected)
	}
}

func panelAt(t *testing.T, m model, p pane) image.Point {
	t.Helper()
	for y := range m.height {
		if on := m.spotAt(image.Pt(5, y)); on.in == onPanel && on.pane == p {
			return image.Pt(5, y)
		}
	}
	t.Fatalf("no line of panel %d is at x 5", p)
	return image.Point{}
}

func TestClick_ARowOfOrchestratorsSelectsIt(t *testing.T) {
	m := shown(t, 80, 24, inEachPanel(10)...)

	m = click(t, m, rowOf(t, m, "orchestrator-01"))

	if m.selected != "orchestrator-01" || m.focus != orchestratorsPane {
		t.Errorf("%s is selected and %d has the focus; want orchestrator-01 and Orchestrators", m.selected, m.focus)
	}
}

func TestWheel_ScrollsOrchestratorsUnderThePointerAndNotWorkers(t *testing.T) {
	m := press(t, shown(t, 80, 24, inEachPanel(10)...), "1")

	for range 3 {
		m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 3, Button: tea.MouseWheelDown})
	}

	if rowAt(m, topOf(m, orchestratorsPane)) != "orchestrator-03" || m.scrolls[workersPane].wheeled || m.selected != "worker-00" {
		t.Errorf("%q is at the top of Orchestrators, Workers was scrolled %t, and %s is selected; want orchestrator-03, Workers not scrolled and worker-00 still selected", rowAt(m, topOf(m, orchestratorsPane)), m.scrolls[workersPane].wheeled, m.selected)
	}
}

func TestEmptyPanel_NamesTheKeyBackToThePanelItCameFrom(t *testing.T) {
	other := listed("standards", "griller", ng.Repo{}, ng.Activity{State: ng.AgentWaiting})
	tests := []struct {
		name   string
		agents []ng.ListedAgent
		keys   string
		want   string
	}{
		{name: "from Workers", agents: manyWorking(2), keys: "0", want: "1  Workers"},
		{name: "from Other agents", agents: append(manyWorking(2), other), keys: "20", want: "2  Other agents"},
		{name: "from another empty panel, the first with agents", agents: manyWorking(2), keys: "20", want: "1  Workers"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, shown(t, 140, 42, tt.agents...), tt.keys)

			if got := text(m); !strings.Contains(got, "No orchestrators.") || !strings.Contains(got, tt.want) {
				t.Errorf("the session panel does not say Orchestrators is empty and %q:\n%s", tt.want, got)
			}
		})
	}
}

// rowOf is a cell on the first line of target's row, as it is drawn now.
func rowOf(t *testing.T, m model, target string) image.Point {
	t.Helper()
	for y := range m.height {
		if rowAt(m, image.Pt(10, y)) == target {
			return image.Pt(10, y)
		}
	}
	t.Fatalf("no row of %s is in view at x 10", target)
	return image.Point{}
}

// topOf and bottomOf are cells on the first and last lines inside panel p.
func topOf(m model, p pane) image.Point {
	return image.Pt(10, m.listPanels()[p].inside().Min.Y)
}

func bottomOf(m model, p pane) image.Point {
	return image.Pt(10, m.listPanels()[p].inside().Max.Y-1)
}

// underHeading is the line of Workers under its first group's heading, while the list is not scrolled.
func underHeading(m model) image.Point {
	return topOf(m, workersPane).Add(image.Pt(0, 1))
}
