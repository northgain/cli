package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func wakeOf(terminal *agenttest.Terminal) Wake {
	return Wake{Terminals: terminal, Harnesses: []ng.Harness{ngtest.Harness{}}, Messages: terminal, Secrets: terminal, Hub: agenttest.Hub()}
}

func scratchWake() WakeInput {
	return WakeInput{Wake: ng.Wake{Agent: ng.ListedAgent{Agent: agenttest.Scratch(), Activity: ng.Activity{State: ng.AgentDone}}, Newest: 7}}
}

func TestWake_SendsNgsLineAndNothingElse(t *testing.T) {
	line := ng.WakeLine()
	tests := []struct {
		name      string
		terminal  *agenttest.Terminal
		wantSent  bool
		wantHeld  ng.HoldReason
		wantTyped string
	}{
		{name: "an agent that is done is woken", terminal: &agenttest.Terminal{State: ng.AgentDone}, wantSent: true},
		{name: "a slow harness is woken once", terminal: &agenttest.Terminal{State: ng.AgentWorking, Draws: 5}, wantSent: true},
		{name: "a blocked agent is not typed to", terminal: &agenttest.Terminal{State: ng.AgentBlocked}},
		{name: "a draft is held and kept", terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought"}, wantHeld: ng.HeldByDraft, wantTyped: "half a thought"},
		{name: "a prompt that does not show is held", terminal: &agenttest.Terminal{State: ng.AgentDone, Hidden: true}, wantHeld: ng.HeldByUnknown},
		{name: "someone reading back is left to read", terminal: &agenttest.Terminal{State: ng.AgentDone, Scrolled: true, Attached: true}, wantHeld: ng.HeldByReading},
		{name: "a history no one reads is left", terminal: &agenttest.Terminal{State: ng.AgentDone, Scrolled: true}, wantSent: true},
		{name: "a line left before is sent and not typed again", terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: line}, wantSent: true},
		{name: "a line left beside the user's text is kept with it", terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "keep this. " + line}, wantHeld: ng.HeldByDraft, wantTyped: "keep this. " + line},
		{
			name:     "the agent blocks before enter, and the line is cleared",
			terminal: &agenttest.Terminal{State: ng.AgentWorking, BeforeEnter: func(t *agenttest.Terminal) { t.State = ng.AgentBlocked }},
		},
		{
			name:     "a question hides the line before enter, and it stays for the next wake",
			terminal: &agenttest.Terminal{State: ng.AgentWorking, BeforeEnter: func(t *agenttest.Terminal) { t.State, t.Hidden = ng.AgentBlocked, true }}, wantTyped: line,
		},
		{name: "ng waits until no one presses keys", terminal: &agenttest.Terminal{State: ng.AgentDone, Keying: 4}, wantSent: true},
		{
			name:     "a key the harness has not drawn yet stops enter",
			terminal: &agenttest.Terminal{State: ng.AgentDone, BeforeEnter: func(t *agenttest.Terminal) { t.Undrawn, t.Keying = " wait", 5 }}, wantHeld: ng.HeldByDraft, wantTyped: line + " wait",
		},
		{name: "a harness that froze is typed to once", terminal: &agenttest.Terminal{State: ng.AgentDone, Draws: 300}, wantSent: true},
		{
			name:     "the user types before enter, and both are kept",
			terminal: &agenttest.Terminal{State: ng.AgentDone, BeforeEnter: func(t *agenttest.Terminal) { t.Typed += " wait" }}, wantHeld: ng.HeldByDraft, wantTyped: line + " wait",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				result, err := wakeOf(tt.terminal).Run(t.Context(), scratchWake())

				if want := (WakeResult{Sent: tt.wantSent, Held: tt.wantHeld}); err != nil || result != want {
					t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
				}
				var sent []string
				var told []ng.PendingMessages
				if tt.wantSent {
					sent, told = []string{line}, []ng.PendingMessages{{Target: "scratch", Newest: 7}}
				}
				if !slices.Equal(tt.terminal.Sent, sent) || !slices.Equal(tt.terminal.Told, told) {
					t.Errorf("sent %q and told the hub %+v, want %q and %+v", tt.terminal.Sent, tt.terminal.Told, sent, told)
				}
				if tt.terminal.Typed != tt.wantTyped {
					t.Errorf("the prompt holds %q, want %q", tt.terminal.Typed, tt.wantTyped)
				}
			})
		})
	}
}

func TestWake_ALineAHubWasNotToldOfIsOnlyToldAgain(t *testing.T) {
	busy := errors.New("the hub is busy")
	terminal := &agenttest.Terminal{State: ng.AgentDone, MarkErr: busy}
	in := scratchWake()

	first, err := wakeOf(terminal).Run(t.Context(), in)
	terminal.MarkErr = nil
	in.Wake.Sent = first.Sent
	second, secondErr := wakeOf(terminal).Run(t.Context(), in)

	if !first.Sent || !errors.Is(err, busy) || !second.Sent || secondErr != nil {
		t.Errorf("Run() = %+v, %v, then %+v, %v; want both sent and only the first failing", first, err, second, secondErr)
	}
	if len(terminal.Sent) != 1 || len(terminal.Told) != 1 {
		t.Errorf("sent %q and told the hub %+v, want once each", terminal.Sent, terminal.Told)
	}
}

func TestWake_ATerminalThatNeverSettlesIsGivenUpOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		terminal := &agenttest.Terminal{State: ng.AgentDone}
		wake := wakeOf(terminal)
		wake.Terminals = restless{terminal}

		result, err := wake.Run(t.Context(), scratchWake())

		if result != (WakeResult{}) || !errors.Is(err, errNotInTime) || terminal.Presses != 0 {
			t.Errorf("Run() = %+v, %v after %d presses, want it given up on with none", result, err, terminal.Presses)
		}
	})
}

// restless is a terminal that changed each time ng is about to type.
type restless struct{ *agenttest.Terminal }

func (restless) Press(context.Context, string, ng.Pane, ng.Keys) (bool, error) { return false, nil }

func TestWake_AFailureNeverSaysTheAgentsSecrets(t *testing.T) {
	terminal := &agenttest.Terminal{State: ng.AgentDone, Secret: "a-made-up-secret-token", PaneErr: errors.New("unknown command: a-made-up-secret-token")}

	_, err := wakeOf(terminal).Run(t.Context(), scratchWake())

	if !errors.Is(err, terminal.PaneErr) || strings.Contains(err.Error(), terminal.Secret) || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("Run() = %v, want why it failed without the secret", err)
	}
}

func TestWake_AnEnterDockerAnsweredTooLateCountsAsSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		terminal := &agenttest.Terminal{State: ng.AgentDone, EnterErr: context.DeadlineExceeded}

		result, err := wakeOf(terminal).Run(t.Context(), scratchWake())

		if err != nil || !result.Sent || len(terminal.Sent) != 1 || len(terminal.Told) != 1 {
			t.Errorf("Run() = %+v, %v with %q sent and %d told, want it sent and told once", result, err, terminal.Sent, len(terminal.Told))
		}
	})
}

func TestWake_OneCancelledBeforeEnterTakesItsLineBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		terminal := &agenttest.Terminal{State: ng.AgentDone, Draws: 2}
		// Cancelled after the line was typed and before the harness has drawn it.
		ctx, cancel := context.WithTimeout(t.Context(), 2*lookAfter+lookAfter/2)
		defer cancel()

		result, err := wakeOf(terminal).Run(ctx, scratchWake())

		if err == nil || result.Sent || terminal.Presses != 2 || terminal.Typed != "" || len(terminal.Sent) != 0 {
			t.Errorf("Run() = %+v, %v with %q typed and %q sent, want the line taken back", result, err, terminal.Typed, terminal.Sent)
		}
	})
}

// leaking fails enter with text of the agent's own, once the wake was ended.
type leaking struct {
	*agenttest.Terminal
	end context.CancelFunc
}

func (l leaking) Press(ctx context.Context, container string, seen ng.Pane, keys ng.Keys) (bool, error) {
	if keys.Key != ng.KeyEnter {
		return l.Terminal.Press(ctx, container, seen, keys) //nolint:wrapcheck // the fake passes on what the other says
	}
	l.end()
	return false, errors.New("unknown command: " + l.Secret)
}

func TestWake_OneEndedAsEnterFailsStillSaysNoSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		defer end()
		terminal := &agenttest.Terminal{State: ng.AgentDone, Secret: "a-made-up-secret-token"}
		wake := wakeOf(terminal)
		wake.Terminals = leaking{terminal, end}

		_, err := wake.Run(ctx, scratchWake())

		if err == nil || strings.Contains(err.Error(), terminal.Secret) {
			t.Errorf("Run() = %v, want why it failed without the secret", err)
		}
	})
}
