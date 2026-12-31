package screen

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
	"github.com/northgain/cli/internal/terminaltest"
)

func TestRun_MovingTheSelectionNeverWaitsOnDocker(t *testing.T) {
	d := &heldDocker{held: make(chan struct{})}
	for _, target := range []string{"alpha", "bravo"} {
		d.Listed = append(d.Listed, agenttest.Container(target, ng.ContainerStopped))
	}
	terminal := terminaltest.Open(t, 140, 42)
	ended := make(chan error, 1)
	go func() {
		_, err := screenOn(terminal, d).Run(t.Context())
		ended <- err
	}()
	terminal.WaitUntil(t, "alpha's row", ended, terminal.Shows("alpha"))
	select {
	case <-d.held:
	case <-time.After(10 * time.Second):
		t.Fatal("Docker was not asked a second time")
	}

	terminal.Forget()
	terminal.Press(t, "j")
	terminal.Press(t, "j")
	// Only the cells that differ are drawn again.
	terminal.WaitUntil(t, "bravo", ended, terminal.Shows("bravo"))
	terminal.Press(t, "q")

	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("Run() = %v, want no error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("quitting waited on Docker")
	}
}

func TestRun_EndsAsCancelledWithItsContextOrCtrlC(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  func(terminal *terminaltest.Terminal, cancel context.CancelFunc)
	}{
		{name: "its context", end: func(_ *terminaltest.Terminal, cancel context.CancelFunc) { cancel() }},
		{name: "ctrl-c", end: func(terminal *terminaltest.Terminal, _ context.CancelFunc) { terminal.Press(t, "\x03") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := &heldDocker{held: make(chan struct{})}
			terminal := terminaltest.Open(t, 140, 42)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ended := make(chan error, 1)
			go func() {
				_, err := screenOn(terminal, d).Run(ctx)
				ended <- err
			}()
			terminal.WaitUntil(t, "Workers", ended, terminal.Shows("Workers"))

			tt.end(terminal, cancel)

			select {
			case err := <-ended:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("Run() = %v, want context.Canceled", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Run did not end")
			}
		})
	}
}

func TestRun_SaysANewerReleaseIsOut(t *testing.T) {
	terminal := terminaltest.Open(t, 140, 42)
	s := screenOn(terminal, &heldDocker{held: make(chan struct{})})
	s.Version = "v0.1.0"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := s.Run(ctx)
		ended <- err
	}()

	terminal.WaitUntil(t, "the newer release", ended, terminal.Shows("↑ "+released+" is out: "))

	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}

// released is the latest release of ng in these tests, and the version of the ng they run unless a test says otherwise.
const released = "v0.2.0"

func latestRelease() setup.CheckUpdate {
	return setup.CheckUpdate{Releases: setuptest.Release(released, nil)}
}

// screenDocker is what the screen reads of Docker in these tests.
type screenDocker interface {
	agent.Lister
	agent.Watcher
	agent.Screens
}

func screenOn(term *terminaltest.Terminal, d screenDocker) Screen {
	layouts := &setuptest.Layouts{}
	return Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d},
		CheckUpdate: latestRelease(), Version: released,
		ReadLayout: setup.ReadLayout{Layouts: layouts}, SaveLayout: setup.SaveLayout{Layouts: layouts},
		In: term.Inner, Out: term.Inner, Now: func() time.Time { return time.Date(2026, 12, 24, 10, 18, 4, 0, time.UTC) },
	}
}

// heldDocker answers its first list, says at once that something changed, and never answers again. It closes held when it is asked a second time.
type heldDocker struct {
	agenttest.Docker
	mu    sync.Mutex
	lists int
	held  chan struct{}
}

func (d *heldDocker) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	d.mu.Lock()
	d.lists++
	lists := d.lists
	d.mu.Unlock()
	if lists == 1 {
		return d.Docker.ListAgents(ctx) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	if lists == 2 {
		close(d.held)
	}
	<-ctx.Done()
	return nil, ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *heldDocker) WatchAgents(ctx context.Context, changed func()) error {
	changed()
	return d.Docker.WatchAgents(ctx, changed) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func TestCutShort_SaysWhatTheSessionShowingNeverGot(t *testing.T) {
	tests := []struct {
		name string
		set  func(t *testing.T, m model) model
		want string
	}{
		{name: "nothing was on its way", set: func(_ *testing.T, m model) model { return m }},
		{name: "a copy was running", set: func(t *testing.T, m model) model {
			t.Helper()
			m, _ = update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})
			return m
		}, want: "What you pasted, and what you typed after it, did not reach alpha."},
		{name: "the agent had not read what was typed", set: func(_ *testing.T, m model) model {
			m.live.lostTyping.Store(true)
			return m
		}, want: "The last of what you typed did not reach alpha."},
		{name: "a session left just before had not read what was typed", set: func(_ *testing.T, m model) model {
			m.leaving = []*liveSession{leftUnread("beta", false)}
			return m
		}, want: "The last of what you typed did not reach beta."},
		{name: "a session left just before had lost a paste, which was said as it was left", set: func(_ *testing.T, m model) model {
			m.leaving = []*liveSession{leftUnread("beta", true)}
			return m
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

			got := cutShort(tt.set(t, m))

			if summary := summaryOf(got); summary != tt.want {
				t.Errorf("cut short %q, want %q", summary, tt.want)
			}
		})
	}
}

func summaryOf(problems []ng.Diagnostic) string {
	if len(problems) == 0 {
		return ""
	}
	return problems[0].Summary
}

func leftUnread(target string, lostPaste bool) *liveSession {
	s := &liveSession{agent: ng.Agent{Target: target}, lostPaste: lostPaste}
	s.lostTyping.Store(true)
	return s
}

func TestRun_OpensWithTheSizesLastSaved(t *testing.T) {
	terminal := terminaltest.Open(t, 140, 42)
	s := screenOn(terminal, &heldDocker{held: make(chan struct{})})
	s.ReadLayout = setup.ReadLayout{Layouts: &setuptest.Layouts{Saved: ng.ScreenLayout{ListsWidth: 60}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := s.Run(ctx)
		ended <- err
	}()

	// The lists' panel and the session's meet where the lists end.
	terminal.WaitUntil(t, "the lists 60 cells wide", ended, terminal.Shows("╰"+strings.Repeat("─", 58)+"╯╰"))

	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}

func TestSaveUnsaved_SavesWhatTheScreenEndedBeforeSavingEvenAfterCtrlC(t *testing.T) {
	tests := []struct {
		name   string
		picked ng.ScreenLayout
		saved  ng.ScreenLayout
		want   ng.ScreenLayout
	}{
		{name: "a drag whose save never ended", picked: ng.ScreenLayout{ListsWidth: 60}, want: ng.ScreenLayout{ListsWidth: 60}},
		{name: "sizes already saved are not written again", picked: ng.ScreenLayout{ListsWidth: 60}, saved: ng.ScreenLayout{ListsWidth: 60}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := &setuptest.Layouts{}
			s := Screen{SaveLayout: setup.SaveLayout{Layouts: file}}
			m := sized(t, 140, 42)
			m.layouts.picked, m.layouts.saved = tt.picked, tt.saved
			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			left := s.saveUnsaved(ctx, m)

			if file.Saved != tt.want || len(left) != 0 {
				t.Errorf("the file holds %+v and the screen left %v; want %+v and nothing left", file.Saved, left, tt.want)
			}
		})
	}
}

func TestSaveUnsaved_SaysWhenTheSaveFails(t *testing.T) {
	file := &setuptest.Layouts{SaveErr: errors.New("save the screen's sizes: permission denied")}
	m := sized(t, 140, 42)
	m.layouts.picked = ng.ScreenLayout{ListsWidth: 60}

	left := (Screen{SaveLayout: setup.SaveLayout{Layouts: file}}).saveUnsaved(t.Context(), m)

	if summary := summaryOf(left); summary != "Not saved: save the screen's sizes: permission denied" {
		t.Errorf("the screen left %q, want why the sizes were not saved", summary)
	}
}

func TestRun_DockerListingNoAgentsThenThemAgainKeepsTheRowTheUserHad(t *testing.T) {
	all := []ng.AgentContainer{agentOf("boss", ng.OrchestratorKind), agentOf("griller", "other"), agentOf("standards", "other")}
	d := &changingDocker{changes: make(chan struct{})}
	d.Listed = all
	terminal := terminaltest.Open(t, 140, 42)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := screenOn(terminal, d).Run(ctx)
		ended <- err
	}()
	terminal.WaitUntil(t, "standards' row", ended, terminal.Shows("standards"))
	terminal.Press(t, "2")
	terminal.Press(t, "j")
	terminal.WaitUntil(t, "standards selected", ended, terminal.Shows("standards is stopped."))

	// Only the cells that differ are drawn again, so each wait looks only at what came after its change.
	terminal.Forget()
	d.set(t)
	terminal.WaitUntil(t, "the list empty", ended, terminal.Shows("Other agents (0)"))
	terminal.Forget()
	d.set(t, all[0], all[1])
	terminal.WaitUntil(t, "griller back alone, and selected", ended, terminal.Shows("griller is stopped."))
	terminal.Forget()
	d.set(t, all...)

	terminal.WaitUntil(t, "standards selected again", ended, terminal.Shows("standards is stopped."))
	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want context.Canceled", err)
	}
}

func agentOf(target, kind string) ng.AgentContainer {
	a := ng.Agent{Target: target, Kind: kind, Harness: "fake"}
	return ng.AgentContainer{Name: a.Container(), Labels: a.Labels(), State: ng.ContainerStopped}
}

// changingDocker lists what the test last set, and tells the screen each time the test sets it.
type changingDocker struct {
	agenttest.Docker
	mu      sync.Mutex
	changes chan struct{}
}

func (d *changingDocker) set(t *testing.T, listed ...ng.AgentContainer) {
	t.Helper()
	d.mu.Lock()
	d.Listed = listed
	d.mu.Unlock()
	select {
	case d.changes <- struct{}{}:
	case <-time.After(10 * time.Second):
		t.Fatal("the screen stopped watching Docker")
	}
}

func (d *changingDocker) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Docker.ListAgents(ctx) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *changingDocker) WatchAgents(ctx context.Context, changed func()) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // only its end matters
		case <-d.changes:
			changed()
		}
	}
}
