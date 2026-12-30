package screen

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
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

func screenOn(term *terminaltest.Terminal, d *heldDocker) Screen {
	return Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d},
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
