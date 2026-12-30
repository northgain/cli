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
		{name: "a row", m: narrow, at: image.Pt(10, 3), in: onRow, pane: workersPane, row: "ng-125"},
		{name: "the question under a row is its row", m: narrow, at: image.Pt(10, 6), in: onRow, pane: workersPane, row: "ng-94"},
		{name: "a group's heading is only its panel", m: narrow, at: image.Pt(10, 2), in: onPanel, pane: workersPane},
		{name: "a panel's title", m: narrow, at: image.Pt(5, 1), in: onPanel, pane: workersPane},
		{name: "a panel's border beside a row", m: narrow, at: image.Pt(0, 3), in: onPanel, pane: workersPane},
		{name: "a panel's empty space", m: narrow, at: image.Pt(10, 12), in: onPanel, pane: workersPane},
		{name: "a row of the lower panel", m: narrow, at: image.Pt(10, 21), in: onRow, pane: othersPane, row: "ui-ideas"},
		{name: "the lower panel's title", m: narrow, at: image.Pt(5, 19), in: onPanel, pane: othersPane},
		{name: "a row beside the session", m: beside, at: image.Pt(10, 3), in: onRow, pane: workersPane, row: "ng-125"},
		{name: "each line of a wrapped question is its row", m: beside, at: image.Pt(10, 7), in: onRow, pane: workersPane, row: "ng-94"},
		{name: "the blank line between groups is only its panel", m: beside, at: image.Pt(10, 8), in: onPanel, pane: workersPane},
		{name: "a row under the blank line between groups", m: beside, at: image.Pt(10, 10), in: onRow, pane: workersPane, row: "api-42"},
		{name: "a row of the lower panel beside the session", m: beside, at: image.Pt(10, 38), in: onRow, pane: othersPane, row: "standards"},
		{name: "the lists' right border", m: beside, at: image.Pt(sideWidth-1, 3), in: onPanel, pane: workersPane},
		{name: "the session's border", m: beside, at: image.Pt(sideWidth, 3), in: inSession},
		{name: "inside the session's panel", m: beside, at: image.Pt(80, 20), in: inSession},
		{name: "the first row of a scrolled list", m: scrolled, at: image.Pt(10, 2), in: onRow, pane: workersPane, row: "agent-09"},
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
		{name: "a row is selected", clicks: []image.Point{{10, 5}}, want: "ng-94"},
		{name: "the line under a row selects it", clicks: []image.Point{{10, 7}}, want: "ng-94"},
		{name: "the selected row again stays", clicks: []image.Point{{10, 3}}, want: "ng-125"},
		{name: "the other panel's title goes to its first agent", clicks: []image.Point{{5, 37}}, want: "standards"},
		{name: "a panel's empty space goes back to the agent it had", clicks: []image.Point{{10, 4}, {5, 37}, {10, 20}}, want: "ng-135"},
		{name: "a group's heading in the panel it is in stays", clicks: []image.Point{{10, 4}, {10, 9}}, want: "ng-135"},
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

func TestClick_DoesNothingUnderADialog(t *testing.T) {
	m := press(t, shown(t, 140, 42, someAgents(t)...), "?")

	m = click(t, m, image.Pt(10, 5))

	if m.selected != "ng-125" || !m.help {
		t.Errorf("a click under the help selected %s, and the help is open: %t", m.selected, m.help)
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

	m, start := update(t, m, tea.MouseClickMsg{X: 80, Y: 20, Button: tea.MouseLeft})

	if got := text(m); start == nil || !strings.Contains(got, "◌ scratch") || !strings.Contains(got, "Starting…") {
		t.Errorf("a click on the session panel did not start the stopped agent:\n%s", got)
	}
}

func TestClick_ARowWhileAttachedLeavesTheSessionAndSelectsIt(t *testing.T) {
	m := shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("beta", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))
	fake := &fakeSession{draws: "marmalade\x1b[?25h"}
	m = onSessionOf(t, m, fake)

	m = click(t, m, image.Pt(10, 4))

	if m.live != nil || m.selected != "beta" {
		t.Errorf("attached %t, %s selected; want the session left and beta selected, not attached", m.live != nil, m.selected)
	}
}

func TestClick_DoesNothingUntilTheUserPausesAfterASessionEnded(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, someAgents(t)...), "")
	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})

	m = click(t, m, image.Pt(10, 5))
	if m.selected != "ng-125" {
		t.Errorf("a click as the session ended selected %s", m.selected)
	}
	m, _ = update(t, m, settledMsg{typed: m.typed})
	if m = click(t, m, image.Pt(10, 5)); m.selected != "ng-94" {
		t.Errorf("%s is selected once the user paused, want ng-94", m.selected)
	}
}

func TestClick_TheListsBorderWhileAttachedStaysInTheSession(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

	m = click(t, m, image.Pt(5, 1))

	if m.live == nil {
		t.Error("a click on a panel's title left the session")
	}
}

func TestWheel_MovesTheSelectionInTheListAsTheArrowsDo(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)

	m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})
	m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelDown})
	m, _ = update(t, m, tea.MouseWheelMsg{X: 10, Y: 5, Button: tea.MouseWheelUp})

	if m.selected != "ng-135" {
		t.Errorf("%s is selected, want ng-135", m.selected)
	}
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
