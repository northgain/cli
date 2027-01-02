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
	Press(ctx context.Context, container string, seen ng.Pane, keys ...ng.Keys) (bool, error)
	LeaveHistory(ctx context.Context, container string) error
}

// WokenMessages has the hub know an agent was woken for its messages.
type WokenMessages interface {
	MarkWoken(ctx context.Context, hub ng.Hub, target string, messages ng.WakeFor) error
}

// GivenSecrets reads the secrets ng gave an agent, which its own answers can hold.
type GivenSecrets interface {
	GivenSecrets(ctx context.Context, container string, names []string) ([]ng.Secret, error)
}

const (
	// mostWaking is how long one wake may take. A harness that froze is waited for that long, so its line is not typed a second time.
	mostWaking = time.Minute
	// mostDrawing is how long what the prompt shows after ng typed may be the line half drawn.
	mostDrawing = 10 * time.Second
	// stillFor is how long no one may have pressed a key before ng types, since a busy harness shows a key only later.
	stillFor = 5 * time.Second
	// lookAfter is how long a harness is given to draw before ng looks at it again.
	lookAfter = 100 * time.Millisecond
	// lookStill is the same while someone presses keys.
	lookStill = time.Second
)

// Wake types ng's one fixed line to an agent that has a message, and sends it. It never sends what the user typed, and sets it aside only where the harness brings it back.
type Wake struct {
	Terminals WakeTerminals
	Harnesses []ng.Harness
	Messages  WokenMessages
	Secrets   GivenSecrets
	Hub       ng.Hub
}

// WakeInput is the agent to wake, as ng.PlanWakes planned it.
type WakeInput struct {
	Wake ng.Wake
}

// WakeResult is what a wake did. With neither set, the agent can no longer be woken, as when it is blocked, and nothing of ng's is sent.
type WakeResult struct {
	// Sent means the line was sent, now or before.
	Sent bool
	// Held is why the agent was not woken though it could be, and empty when it was or could not.
	Held ng.HoldReason
}

// Run wakes the agent, then tells the hub. A run that sent the line and could not tell the hub returns Sent with the error, so the next one only tells the hub.
func (w Wake) Run(ctx context.Context, in WakeInput) (WakeResult, error) {
	agent := in.Wake.Agent.Agent
	result := WakeResult{Sent: in.Wake.Sent}
	if !result.Sent {
		var err error
		if result, err = w.wake(ctx, agent); err != nil || !result.Sent {
			return result, w.redacted(ctx, agent, err)
		}
	}
	// The line was sent, so the hub is told even when ng is ending.
	telling, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostReading)
	defer cancel()
	if err := w.Messages.MarkWoken(telling, w.Hub, agent.Target, in.Wake.WakeFor); err != nil {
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

func (w Wake) wake(ctx context.Context, agent ng.Agent) (result WakeResult, err error) {
	harness, known := ng.FindHarness(w.Harnesses, agent.Harness)
	if !known {
		return WakeResult{}, fmt.Errorf("wake %s: ng does not know its harness", agent.Target)
	}
	ctx, cancel := context.WithTimeout(ctx, mostWaking)
	defer cancel()
	container, line := agent.Container(), ng.WakeLine()
	var drawing <-chan time.Time
	typed, late := false, false
	defer func() {
		if typed && ctx.Err() != nil && !result.Sent {
			w.takeBack(ctx, container, harness)
		}
	}()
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
			sent, err := w.enter(ctx, container, harness, look.pane)
			if err != nil || sent {
				return WakeResult{Sent: sent}, err
			}
		case typed && (!late || look.prompt.Empty()):
			// The harness may not have drawn the line yet.
		case !look.prompt.Found():
			return WakeResult{Held: ng.HeldByUnknown}, nil
		case !look.prompt.Empty() && look.pane.Idle < stillFor:
			return WakeResult{Held: ng.HeldByDraft}, nil
		case agent.CanSetAside(look.state, look.pane, look.prompt):
			// Cut off midway, ng could not know whether the line was sent, and nothing on the screen would tell.
			sent, err := w.press(context.WithoutCancel(ctx), container, look.pane,
				ng.Keys{Key: agent.StashKey, Times: 1}, ng.Keys{Text: line}, ng.Keys{Key: ng.KeyEnter, Times: 1})
			if err != nil || sent {
				return WakeResult{Sent: sent}, err
			}
		case !look.prompt.Empty():
			return WakeResult{Held: ng.HeldByDraft}, nil
		default:
			if typed, err = w.press(ctx, container, look.pane, ng.Keys{Text: line}); err != nil {
				// It may have been typed all the same.
				typed = true
				return WakeResult{}, err
			}
			if typed {
				drawing = time.After(mostDrawing)
			}
		}
		again := lookAfter
		if look.pane.Idle < stillFor {
			again = lookStill
		}
		select {
		case <-ctx.Done():
			return WakeResult{}, fmt.Errorf("wake %s: %w", agent.Target, ended(ctx))
		case <-drawing:
			late = true
		case <-time.After(again):
		}
	}
}

// errNotInTime is an agent ng could never be sure of what it would send to, as while its terminal changes at every look or its harness draws nothing.
var errNotInTime = errors.New("it could not be woken in time")

func ended(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errNotInTime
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

// enter sends the line, and goes on to its end once begun, even when the wake is cancelled, so ng always knows whether it was sent.
func (w Wake) enter(ctx context.Context, container string, harness ng.Harness, seen ng.Pane) (bool, error) {
	ctx = context.WithoutCancel(ctx)
	sent, err := w.press(ctx, container, seen, ng.Keys{Key: ng.KeyEnter, Times: 1})
	if err == nil {
		return sent, nil
	}
	// A Docker that answered too late may still have pressed it, which an empty prompt shows.
	if look, lookErr := w.look(ctx, container, harness); lookErr == nil && look.prompt.Empty() {
		return true, nil
	}
	return false, err
}

// takeBack clears the line of a wake that ended before it was sent. One it cannot clear stays, and the next wake sends it.
func (w Wake) takeBack(ctx context.Context, container string, harness ng.Harness) {
	ctx = context.WithoutCancel(ctx)
	look, err := w.look(ctx, container, harness)
	if err != nil || !look.prompt.Holds(ng.WakeLine()) {
		return
	}
	_, _ = w.press(ctx, container, look.pane, ng.Keys{Key: ng.KeyBackspace, Times: len(ng.WakeLine())}) //nolint:errcheck // the wake already says why it ended
}

// press reports false, having typed nothing, while someone presses keys or when the terminal changed since seen was read.
func (w Wake) press(ctx context.Context, container string, seen ng.Pane, keys ...ng.Keys) (bool, error) {
	if seen.Idle < stillFor {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	return w.Terminals.Press(ctx, container, seen, keys...) //nolint:wrapcheck // the adapter names the container
}

// redacted is err without the secrets of agent, which can make its own tmux answer with one.
func (w Wake) redacted(ctx context.Context, agent ng.Agent, err error) error {
	if err == nil {
		return nil
	}
	// A wake that was ended says why too.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostReading)
	defer cancel()
	secrets, secretsErr := w.Secrets.GivenSecrets(ctx, agent.Container(), ng.SecretEnv(w.Harnesses...))
	if secretsErr != nil {
		return fmt.Errorf("wake %s: it failed, and ng could not read its secrets to leave them out of why: %w", agent.Target, secretsErr)
	}
	return redacted(err, secrets)
}
