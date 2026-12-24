package screen

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_MovingTheSelectionNeverWaitsOnDocker(t *testing.T) {
	d := &heldDocker{held: make(chan struct{})}
	for _, target := range []string{"alpha", "bravo"} {
		a := ng.Agent{Target: target, Kind: "worker", Harness: "fake"}
		d.Listed = append(d.Listed, ng.AgentContainer{Name: a.Container(), Labels: a.Labels(), State: ng.ContainerStopped})
	}
	terminal := openTerminal(t)
	ended := make(chan error, 1)
	go func() {
		ended <- screenOn(terminal, d).Run(t.Context())
	}()
	terminal.waitFor(t, "start worker alpha")
	select {
	case <-d.held:
	case <-time.After(10 * time.Second):
		t.Fatal("Docker was not asked a second time")
	}

	terminal.press(t, "j")
	// Only the cells that differ are drawn again.
	terminal.waitFor(t, "bravo")
	terminal.press(t, "q")

	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("Run() = %v, want no error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("quitting waited on Docker")
	}
}

func TestRun_EndsWithItsContext(t *testing.T) {
	d := &heldDocker{held: make(chan struct{})}
	terminal := openTerminal(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		ended <- screenOn(terminal, d).Run(ctx)
	}()
	terminal.waitFor(t, "Workers")

	cancel()

	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Run() = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not end with its context")
	}
}

func screenOn(term *terminal, d *heldDocker) Screen {
	return Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d},
		In: term.inner, Out: term.inner, Now: func() time.Time { return time.Date(2026, 12, 24, 10, 18, 4, 0, time.UTC) },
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
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *heldDocker) WatchActivity(ctx context.Context, _ string, _ func()) error {
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

// terminal is a pseudo-terminal: inner is the end the screen is on, and what it draws there is kept.
type terminal struct {
	outer, inner *os.File
	mu           sync.Mutex
	drawn        bytes.Buffer
}

func openTerminal(t *testing.T) *terminal {
	t.Helper()
	outer, inner, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _, _ = inner.Close(), outer.Close() }) //nolint:errcheck // the test is over
	if err := pty.Setsize(outer, &pty.Winsize{Rows: 42, Cols: 140}); err != nil {
		t.Fatal(err)
	}
	term := &terminal{outer: outer, inner: inner}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := outer.Read(buf)
			term.mu.Lock()
			term.drawn.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return term
}

func (term *terminal) press(t *testing.T, keys string) {
	t.Helper()
	term.mu.Lock()
	term.drawn.Reset()
	term.mu.Unlock()
	if _, err := term.outer.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// waitFor waits for text to be drawn since the last key.
func (term *terminal) waitFor(t *testing.T, text string) {
	t.Helper()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	late := time.After(10 * time.Second)
	for {
		term.mu.Lock()
		drawn := term.drawn.String()
		term.mu.Unlock()
		if strings.Contains(drawn, text) {
			return
		}
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("%q was not drawn, only %q", text, drawn)
		}
	}
}
