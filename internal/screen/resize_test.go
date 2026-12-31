package screen

import (
	"errors"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/ng"
)

func TestDrag_TheListsEdgeMovesWithinItsLimits(t *testing.T) {
	tests := []struct {
		name     string
		from, to int
		want     int
	}{
		{name: "the lists' edge to the right", from: leastListsWidth - 1, to: 60, want: 61},
		{name: "the session's edge to the right", from: leastListsWidth, to: 60, want: 60},
		{name: "never narrower than the least lists", from: leastListsWidth - 1, to: 2, want: leastListsWidth},
		{name: "never leaving the session less than its least", from: leastListsWidth - 1, to: 139, want: 140 - leastSession},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, 140, 42, someAgents(t)...)

			m, _ = drag(t, m, image.Pt(tt.from, 10), image.Pt(tt.to, 10))

			panels := m.listPanels()
			if got := m.sessionPanel().Min.X; got != tt.want || panels[workersPane].at.Dx() != tt.want || panels[othersPane].at.Dx() != tt.want {
				t.Errorf("the session starts at %d, the lists are %d and %d wide; want all %d", got, panels[workersPane].at.Dx(), panels[othersPane].at.Dx(), tt.want)
			}
		})
	}
}

// At 140x42 the lists have 40 lines: Orchestrators 3 high on lines 1 to 3, Workers 33, and Other agents 4 from line 37.
// At 80x24 they have 22: Other agents 4 from line 19.
func TestDrag_ABorderBetweenListsMovesWithinItsLimits(t *testing.T) {
	tests := []struct {
		name          string
		width, height int
		from, to      int
		resized       pane
		want          int
	}{
		{name: "Orchestrators' lower edge down", width: 140, height: 42, from: 3, to: 7, resized: orchestratorsPane, want: 7},
		{name: "Workers' title down", width: 140, height: 42, from: 4, to: 8, resized: orchestratorsPane, want: 7},
		{name: "Other agents' title up", width: 140, height: 42, from: 37, to: 32, resized: othersPane, want: 9},
		{name: "Workers' lower edge up", width: 140, height: 42, from: 36, to: 34, resized: othersPane, want: 6},
		{name: "Other agents' title up in a narrow window", width: 80, height: 24, from: 19, to: 16, resized: othersPane, want: 7},
		{name: "Orchestrators never shorter than one line", width: 140, height: 42, from: 3, to: 1, resized: orchestratorsPane, want: leastListHeight},
		{name: "Other agents never shorter than one line", width: 140, height: 42, from: 37, to: 41, resized: othersPane, want: leastListHeight},
		{name: "Orchestrators take from Other agents, down to their least, before Workers' least", width: 140, height: 42, from: 3, to: 41, resized: orchestratorsPane, want: 40 - 2*leastListHeight},
		{name: "Other agents never leave Workers less than one line", width: 140, height: 42, from: 37, to: 1, resized: othersPane, want: 40 - 2*leastListHeight},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, tt.width, tt.height, someAgents(t)...)

			m, _ = drag(t, m, image.Pt(5, tt.from), image.Pt(5, tt.to))

			panels := m.listPanels()
			if got := panels[tt.resized].at.Dy(); got != tt.want {
				t.Errorf("the panel is %d lines high, want %d", got, tt.want)
			}
			if panels[orchestratorsPane].at.Min.Y != 1 || panels[orchestratorsPane].at.Max.Y != panels[workersPane].at.Min.Y ||
				panels[workersPane].at.Max.Y != panels[othersPane].at.Min.Y || panels[othersPane].at.Max.Y != tt.height-1 {
				t.Errorf("the panels span %v, %v and %v; want them to fill lines 1 to %d with no gap", panels[orchestratorsPane].at, panels[workersPane].at, panels[othersPane].at, tt.height-1)
			}
			for p, panel := range panels {
				if panel.at.Dy() < leastListHeight {
					t.Errorf("panel %d is %d lines high, less than its least", p, panel.at.Dy())
				}
			}
		})
	}
}

func TestDrag_OrchestratorsComeBackWhereTheyStartedWhileOtherAgentsAreSqueezed(t *testing.T) {
	m := shown(t, 140, 24, someAgents(t)...)
	m.layouts.picked = ng.ScreenLayout{OrchestratorsHeight: 20, OthersHeight: 15}
	edge := m.listPanels()[orchestratorsPane].at.Max.Y - 1

	m, _ = update(t, m, tea.MouseClickMsg{X: 5, Y: edge, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 5, Y: edge - 1, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 5, Y: edge, Button: tea.MouseLeft})

	if got := m.listPanels()[orchestratorsPane].at.Dy(); got != 16 {
		t.Errorf("Orchestrators are %d lines high, want 16, where the drag started", got)
	}
}

func TestUpdate_ASmallerWindowKeepsTheLimitsAndALargerOneGivesThePickedSizesBack(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(139, 10))
	m, _ = drag(t, m, image.Pt(5, m.listPanels()[othersPane].at.Min.Y), image.Pt(5, 2))

	smaller, _ := update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	larger, _ := update(t, smaller, tea.WindowSizeMsg{Width: 140, Height: 42})

	if got, want := smaller.sessionPanel().Min.X, 120-leastSession; got != want {
		t.Errorf("in a smaller window the session starts at %d, want %d", got, want)
	}
	if got, want := smaller.listPanels()[workersPane].at.Dy(), leastListHeight; got != want {
		t.Errorf("in a smaller window Workers is %d lines high, want %d", got, want)
	}
	if got, want := larger.sessionPanel().Min.X, 140-leastSession; got != want {
		t.Errorf("back in the larger window the session starts at %d, want %d", got, want)
	}
	if got, want := larger.listPanels()[workersPane].at.Dy(), leastListHeight; got != want {
		t.Errorf("back in the larger window Workers is %d lines high, want %d", got, want)
	}
}

func TestDrag_AnUnmovedPressOnABorderIsAClick(t *testing.T) {
	t.Run("the lower panel's title focuses it", func(t *testing.T) {
		m := shown(t, 140, 42, someAgents(t)...)
		title := image.Pt(5, m.listPanels()[othersPane].at.Min.Y)

		pressed, _ := update(t, m, tea.MouseClickMsg{X: title.X, Y: title.Y, Button: tea.MouseLeft})
		released, _ := update(t, pressed, tea.MouseReleaseMsg{X: title.X, Y: title.Y, Button: tea.MouseLeft})

		if pressed.selected != "ng-125" || released.selected != "standards" {
			t.Errorf("pressed selects %s and released %s; want nothing until the release, then standards", pressed.selected, released.selected)
		}
	})
	t.Run("the session's edge attaches as enter does", func(t *testing.T) {
		m := shown(t, 140, 42, someAgents(t)...)

		m = click(t, m, image.Pt(leastListsWidth, 10))

		if got := m.bottomBar(); !strings.Contains(got, "no session opens for ng-125 in this test") {
			t.Errorf("the bottom bar says %q, want the attach to ng-125 tried", got)
		}
	})
}

func TestDrag_SavesWhenItEndsOneSaveAtATime(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	var saved []ng.ScreenLayout
	m.saveSizes = func(picked ng.ScreenLayout) tea.Cmd {
		saved = append(saved, picked)
		return nil
	}

	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(49, 10))
	m, _ = drag(t, m, image.Pt(49, 10), image.Pt(59, 10))
	afterFirst, _ := update(t, m, savedLayoutMsg{})
	afterSecond, _ := update(t, afterFirst, savedLayoutMsg{})

	want := []ng.ScreenLayout{{ListsWidth: 50}, {ListsWidth: 60}}
	if len(saved) != 2 || saved[0] != want[0] || saved[1] != want[1] {
		t.Errorf("saved %+v, want %+v: the second drag's sizes once the first save ended", saved, want)
	}
	if afterSecond.layouts.saving != nil {
		t.Errorf("a save is still running after both ended")
	}
}

func TestDrag_AFailedSaveSaysSoAndIsNotTriedAgainForTheSameSizes(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	saves := 0
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd {
		saves++
		return nil
	}

	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(49, 10))
	m, _ = update(t, m, savedLayoutMsg{err: errors.New("save the screen's sizes: permission denied")})

	if saves != 1 {
		t.Errorf("saved %d times, want once", saves)
	}
	if got := m.bottomBar(); !strings.Contains(got, "Not saved: save the screen's sizes: permission denied") {
		t.Errorf("the bottom bar says %q, want why the sizes were not saved", got)
	}
}

func TestDrag_DoesNothingUnderADialog(t *testing.T) {
	m := press(t, shown(t, 140, 42, someAgents(t)...), "?")

	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(60, 10))

	if got := m.sessionPanel().Min.X; got != leastListsWidth {
		t.Errorf("under the help the session starts at %d, want %d", got, leastListsWidth)
	}
}

func TestDrag_ThereIsNoListsEdgeInANarrowWindow(t *testing.T) {
	m := shown(t, 80, 24, someAgents(t)...)

	if _, on := m.borderAt(image.Pt(79, 10)); on {
		t.Error("the narrow window's right edge is a border to drag")
	}
}

// drag presses the left button at from, moves it to to, and lets it go there.
func drag(t *testing.T, m model, from, to image.Point) (model, tea.Cmd) {
	t.Helper()
	m, _ = update(t, m, tea.MouseClickMsg{X: from.X, Y: from.Y, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: to.X, Y: to.Y, Button: tea.MouseLeft})
	return update(t, m, tea.MouseReleaseMsg{X: to.X, Y: to.Y, Button: tea.MouseLeft})
}

func TestDrag_APressThatSlipsWithoutChangingASizeIsAClick(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	title := image.Pt(5, m.listPanels()[othersPane].at.Min.Y)
	saves := 0
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd {
		saves++
		return nil
	}

	m, _ = drag(t, m, title, title.Add(image.Pt(3, 0)))

	if m.selected != "standards" || saves != 0 || m.layouts.picked != (ng.ScreenLayout{}) {
		t.Errorf("selected %s, saved %d times, picked %+v; want standards selected and no sizes picked or saved", m.selected, saves, m.layouts.picked)
	}
}

func TestDrag_ADragWhoseReleaseADialogTookEndsThereAndIsSaved(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	var saved []ng.ScreenLayout
	m.saveSizes = func(picked ng.ScreenLayout) tea.Cmd {
		saved = append(saved, picked)
		return nil
	}
	m, _ = update(t, m, tea.MouseClickMsg{X: leastListsWidth - 1, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	m = press(t, m, "?")
	m, _ = update(t, m, tea.MouseReleaseMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	m, _ = update(t, m, tea.MouseClickMsg{X: 80, Y: 20, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 100, Y: 20, Button: tea.MouseLeft})

	if m.dragging.active || m.sessionPanel().Min.X != 50 {
		t.Errorf("dragging %t and the session starts at %d; want the drag over where the dialog took it, at 50", m.dragging.active, m.sessionPanel().Min.X)
	}
	if len(saved) != 1 || saved[0] != (ng.ScreenLayout{ListsWidth: 50}) {
		t.Errorf("saved %+v, want the sizes the drag picked, once", saved)
	}
}

func TestDrag_APressAfterAReleaseTheTerminalNeverSentEndsTheDrag(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	m, _ = update(t, m, tea.MouseClickMsg{X: leastListsWidth - 1, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 49, Y: 10, Button: tea.MouseLeft})

	m = click(t, m, image.Pt(5, m.listPanels()[othersPane].at.Min.Y+1))

	if m.dragging.active || m.sessionPanel().Min.X != 50 || m.selected != "standards" {
		t.Errorf("dragging %t, the session starts at %d, %s selected; want the drag over at 50 and the press a click that selects standards", m.dragging.active, m.sessionPanel().Min.X, m.selected)
	}
}

func TestDrag_NoneStartsWhileTheUserPausesAfterASessionEnded(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	m.typing = true

	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(60, 10))

	if got := m.sessionPanel().Min.X; got != leastListsWidth {
		t.Errorf("the session starts at %d, want %d", got, leastListsWidth)
	}
}

func TestDrag_ASizeAlreadySavedIsNotSavedAgain(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	saves := 0
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd {
		saves++
		return nil
	}
	m.layouts.saved = ng.ScreenLayout{ListsWidth: 50}
	m.layouts.picked = m.layouts.saved

	m, _ = update(t, m, tea.MouseClickMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 55, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseReleaseMsg{X: 49, Y: 10, Button: tea.MouseLeft})

	if saves != 0 {
		t.Errorf("saved %d times, want none for the sizes the file holds", saves)
	}
}

func TestDrag_AfterAFailedSaveNoDragSavesOrSaysItAgain(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	saves := 0
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd {
		saves++
		return nil
	}
	m, _ = drag(t, m, image.Pt(leastListsWidth-1, 10), image.Pt(49, 10))
	m, _ = update(t, m, savedLayoutMsg{err: errors.New("save the screen's sizes: the home directory is not known")})

	m, _ = drag(t, m, image.Pt(49, 10), image.Pt(59, 10))

	if _, unsaved := m.unsaved(); saves != 1 || unsaved {
		t.Errorf("saved %d times, unsaved at quit %t; want one save, and nothing for quitting to save", saves, unsaved)
	}
}

func TestDrag_ABorderASessionTookAwayMidDragChangesNoSize(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	picked := ng.ScreenLayout{ListsWidth: 45, OthersHeight: 4}
	m.layouts.picked, m.layouts.saved = picked, picked
	m, _ = update(t, m, tea.MouseClickMsg{X: 5, Y: 37, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 42})
	// A session opened in a window too narrow for the lists beside it fills the window.
	m.live = &liveSession{}

	m, _ = update(t, m, tea.MouseMotionMsg{X: 5, Y: 20, Button: tea.MouseLeft})

	if m.layouts.picked != picked || m.dragging.resized {
		t.Errorf("picked %+v, resized %t; want %+v kept and nothing resized", m.layouts.picked, m.dragging.resized, picked)
	}
}
