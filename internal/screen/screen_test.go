package screen

import (
	"context"
	"errors"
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
	// The panel may be drawn before the agents are listed, and then only the name is added to its title.
	terminal.WaitUntil(t, "alpha's session", ended, terminal.Shows("· alpha"))
	select {
	case <-d.held:
	case <-time.After(10 * time.Second):
		t.Fatal("Docker was not asked a second time")
	}

	terminal.Forget()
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

func screenOn(term *terminaltest.Terminal, d *heldDocker) Screen {
	return Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d},
		CheckUpdate: latestRelease(), Version: released,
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
