package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// WakeTerminals reads and types to the harness in a container.
// Press types only while the terminal is as the pane it is given says, and reports whether it did.
type WakeTerminals interface {
	Pane(ctx context.Context, container string) (ng.Pane, error)
	Activity(ctx context.Context, container string) (ng.Activity, error)
	Screen(ctx context.Context, container string, look ng.ScreenLook) (string, error)
	Press(ctx context.Context, container string, seen ng.Pane, keys ng.Keys) (bool, error)
	LeaveHistory(ctx context.Context, container string) error
}

// WokenMessages has the hub know an agent was woken for its messages.
type WokenMessages interface {
	MarkWoken(ctx context.Context, hub ng.Hub, target string, newest int64) error
}

const (
	// mostWaking is how long one wake may take, and mostDrawing how long the harness may take to show the line ng typed.
	mostWaking  = 30 * time.Second
	mostDrawing = 10 * time.Second
	// lookAfter is how long a harness is given to draw before ng looks at it again.
	lookAfter = 100 * time.Millisecond
)

// Wake types ng's one fixed line to an agent that has a message, and sends it. It never sends or changes what the user typed.
type Wake struct {
	Terminals WakeTerminals
	Harnesses []ng.Harness
	Messages  WokenMessages
	Hub       ng.Hub
}

// WakeInput is the agent to wake, as ng.PlanWakes planned it.
type WakeInput struct {
	Wake ng.Wake
}

// WakeResult is what a wake did. With neither set, the agent can no longer be woken, as when it is blocked, and nothing of ng's is sent.
type WakeResult struct {
	// Typed means the line was sent, now or before.
	Typed bool
	// Held is why the agent was not woken though it could be, and empty when it was or could not.
	Held ng.HoldReason
}

// Run wakes the agent, then tells the hub. A run that was sent and could not tell the hub returns Typed with the error, so the line is never typed twice for one message.
func (w Wake) Run(ctx context.Context, in WakeInput) (WakeResult, error) {
	agent := in.Wake.Agent.Agent
	result := WakeResult{Typed: in.Wake.Typed}
	if !result.Typed {
		var err error
		if result, err = w.wake(ctx, agent); err != nil || !result.Typed {
			return result, err
		}
	}
	// The line was sent, so the hub is told even when ng is ending.
	telling, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostReading)
	defer cancel()
	if err := w.Messages.MarkWoken(telling, w.Hub, agent.Target, in.Wake.Newest); err != nil {
		return result, err //nolint:wrapcheck // the adapter names the hub and the agent
	}
	return result, nil
}

// wakeLook is an agent as ng last looked at it. Its pane was read first, so a key pressed since any of it was read shows as a change.
type wakeLook struct {
	pane   ng.Pane
	state  ng.AgentState
	prompt ng.Prompt
}

func (w Wake) wake(ctx context.Context, agent ng.Agent) (WakeResult, error) {
	harness, known := ng.FindHarness(w.Harnesses, agent.Harness)
	if !known {
		return WakeResult{}, fmt.Errorf("wake %s: ng does not know its harness", agent.Target)
	}
	ctx, cancel := context.WithTimeout(ctx, mostWaking)
	defer cancel()
	container, line := agent.Container(), ng.WakeLine()
	var drawing <-chan time.Time
	typed, late := false, false
	for {
		look, err := w.look(ctx, container, harness)
		if err != nil {
			return WakeResult{}, err
		}
		switch {
		case look.pane.Scrolled && look.pane.Attached:
			if !look.state.Wakeable() {
				return WakeResult{}, nil
			}
			return WakeResult{Held: ng.HeldByReading}, nil
		case look.pane.Scrolled:
			if err := w.Terminals.LeaveHistory(ctx, container); err != nil {
				return WakeResult{}, err //nolint:wrapcheck // the adapter names the container
			}
			continue
		case !look.state.Wakeable():
			// Where a question hides the line, no key would reach it. It stays, and the next wake finds it and sends it.
			if !look.prompt.Holds(line) {
				return WakeResult{}, nil
			}
			cleared, err := w.press(ctx, container, look.pane, ng.Keys{Key: ng.KeyBackspace, Times: len(line)})
			if err != nil || cleared {
				return WakeResult{}, err
			}
		case look.prompt.Holds(line):
			sent, err := w.press(ctx, container, look.pane, ng.Keys{Key: ng.KeyEnter, Times: 1})
			if err != nil || sent {
				return WakeResult{Typed: sent}, err
			}
		case typed && !late:
			// The harness may not have drawn the line yet.
		case !look.prompt.Found(), typed && look.prompt.Empty():
			return WakeResult{Held: ng.HeldByUnknown}, nil
		case !look.prompt.Empty():
			return WakeResult{Held: ng.HeldByDraft}, nil
		default:
			if typed, err = w.press(ctx, container, look.pane, ng.Keys{Text: line}); err != nil {
				return WakeResult{}, err
			}
			if typed {
				drawing = time.After(mostDrawing)
			}
		}
		select {
		case <-ctx.Done():
			return WakeResult{}, fmt.Errorf("wake %s: %w", agent.Target, ended(ctx))
		case <-drawing:
			late = true
		case <-time.After(lookAfter):
		}
	}
}

// errKeptChanging is an agent whose terminal changed at every look, so ng could never be sure of what it would send.
var errKeptChanging = errors.New("its terminal kept changing")

func ended(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errKeptChanging
	}
	return ctx.Err() //nolint:wrapcheck // the caller says what it was doing
}

func (w Wake) look(ctx context.Context, container string, harness ng.Harness) (wakeLook, error) {
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	pane, err := w.Terminals.Pane(ctx, container)
	if err != nil {
		return wakeLook{}, err //nolint:wrapcheck // the adapter names the container
	}
	activity, err := w.Terminals.Activity(ctx, container)
	if err != nil {
		return wakeLook{}, err //nolint:wrapcheck // the adapter names the container
	}
	screen, err := w.Terminals.Screen(ctx, container, ng.ScreenLook{Lines: wholeScreen, Styled: true})
	if err != nil {
		return wakeLook{}, err //nolint:wrapcheck // the adapter names the container
	}
	return wakeLook{pane: pane, state: activity.State, prompt: harness.Prompt(screen)}, nil
}

func (w Wake) press(ctx context.Context, container string, seen ng.Pane, keys ng.Keys) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	return w.Terminals.Press(ctx, container, seen, keys) //nolint:wrapcheck // the adapter names the container
}
