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

func (restless) Press(context.Context, string, ng.Pane, ...ng.Keys) (bool, error) { return false, nil }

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

func (l leaking) Press(ctx context.Context, container string, seen ng.Pane, keys ...ng.Keys) (bool, error) {
	if keys[0].Key != ng.KeyEnter {
		return l.Terminal.Press(ctx, container, seen, keys...) //nolint:wrapcheck // the fake passes on what the other says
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

func TestWake_SetsADraftAsideAndBringsItBack(t *testing.T) {
	line := ng.WakeLine()
	tests := []struct {
		name        string
		terminal    *agenttest.Terminal
		madeBefore  bool
		wantHeld    ng.HoldReason
		wantTyped   string
		wantStashed string
	}{
		{name: "a draft comes back once the line is sent", terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought"}, wantTyped: "half a thought"},
		{name: "nothing typed", terminal: &agenttest.Terminal{State: ng.AgentWaiting}},
		{
			name:     "what the user typed while the harness was frozen is not sent",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought", Undrawn: " and more", Frozen: true}, wantTyped: "half a thought and more",
		},
		{
			name:     "the same with nothing on the screen",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Undrawn: "a thought", Frozen: true}, wantTyped: "a thought",
		},
		{
			name:     "a stash the user made is neither overwritten nor sent",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought", Stashed: "the user's"}, wantHeld: ng.HeldByDraft, wantTyped: "half a thought", wantStashed: "the user's",
		},
		{
			name:     "a stash the user made beside an empty prompt does not hold the wake",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Stashed: "the user's"}, wantTyped: "the user's",
		},
		{name: "a working agent's draft is held", terminal: &agenttest.Terminal{State: ng.AgentWorking, Typed: "half a thought"}, wantHeld: ng.HeldByDraft, wantTyped: "half a thought"},
		{
			name:     "an agent made before ng bound the key keeps its draft",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought"}, madeBefore: true, wantHeld: ng.HeldByDraft, wantTyped: "half a thought",
		},
		{
			name:     "the agent blocks first, and nothing is typed",
			terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought", BeforeEnter: func(t *agenttest.Terminal) { t.State = ng.AgentBlocked }}, wantTyped: "half a thought",
		},
		{name: "a line left before is sent, not set aside", terminal: &agenttest.Terminal{State: ng.AgentDone, Typed: line}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				in := scratchWake()
				if !tt.madeBefore {
					in.Wake.Agent.StashKey = ng.KeyStash
				}

				result, err := wakeOf(tt.terminal).Run(t.Context(), in)

				wantSent := tt.wantHeld == "" && tt.terminal.State != ng.AgentBlocked
				if want := (WakeResult{Sent: wantSent, Held: tt.wantHeld}); err != nil || result != want {
					t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
				}
				var sent []string
				if wantSent {
					sent = []string{line}
				}
				if !slices.Equal(tt.terminal.Sent, sent) {
					t.Errorf("sent %q, want %q", tt.terminal.Sent, sent)
				}
				if typed := tt.terminal.Typed + tt.terminal.Undrawn; typed != tt.wantTyped || tt.terminal.Stashed != tt.wantStashed {
					t.Errorf("the prompt holds %q and the stash %q, want %q and %q", typed, tt.terminal.Stashed, tt.wantTyped, tt.wantStashed)
				}
			})
		})
	}
}

func TestWake_OneThatFailedAsItSetADraftAsideIsNotCountedAsSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		terminal := &agenttest.Terminal{State: ng.AgentDone, Typed: "half a thought"}
		in := scratchWake()
		in.Wake.Agent.StashKey = ng.KeyStash
		wake := wakeOf(terminal)
		wake.Terminals = unreachable{terminal}

		result, err := wake.Run(t.Context(), in)

		if err == nil || result.Sent || len(terminal.Told) != 0 || terminal.Typed != "half a thought" {
			t.Errorf("Run() = %+v, %v with %d told, want it failed and the hub not told", result, err, len(terminal.Told))
		}
	})
}

// unreachable is a terminal no key gets to, as when Docker stops answering.
type unreachable struct{ *agenttest.Terminal }

func (unreachable) Press(context.Context, string, ng.Pane, ...ng.Keys) (bool, error) {
	return false, errors.New("docker does not answer")
}
