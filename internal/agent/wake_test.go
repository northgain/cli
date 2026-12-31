package agent

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func wakeOf(terminal *agenttest.Terminal) Wake {
	return Wake{Terminals: terminal, Harnesses: []ng.Harness{ngtest.Harness{}}, Messages: terminal, Hub: agenttest.Hub()}
}

func scratchWake() WakeInput {
	return WakeInput{Wake: ng.Wake{Agent: ng.ListedAgent{Agent: agenttest.Scratch(), Activity: ng.Activity{State: ng.AgentDone}}, Newest: 7}}
}

func TestWake_SendsNgsLineAndNothingElse(t *testing.T) {
	line := ng.WakeLine()
	tests := []struct {
		name     string
		terminal *agenttest.Terminal
		wantSent bool
		wantHeld ng.HoldReason
		// wantTyped is what the prompt holds after.
		wantTyped string
	}{
		{name: "an agent that is done is woken", terminal: &agenttest.Terminal{State: ng.AgentDone}, wantSent: true},
		{name: "a slow harness is woken once", terminal: &agenttest.Terminal{State: ng.AgentWorking, Draws: 5}, wantSent: true},
		{name: "a blocked agent is not typed to", terminal: &agenttest.Terminal{State: ng.AgentBlocked}},
		{name: "an agent whose harness has not said is not typed to", terminal: &agenttest.Terminal{State: ng.AgentRunning}},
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
		{
			name:     "the user types before enter, and both are kept",
			terminal: &agenttest.Terminal{State: ng.AgentDone, BeforeEnter: func(t *agenttest.Terminal) { t.Typed += " wait" }}, wantHeld: ng.HeldByDraft, wantTyped: line + " wait",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				result, err := wakeOf(tt.terminal).Run(t.Context(), scratchWake())

				if want := (WakeResult{Typed: tt.wantSent, Held: tt.wantHeld}); err != nil || result != want {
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
	in.Wake.Typed = first.Typed
	second, secondErr := wakeOf(terminal).Run(t.Context(), in)

	if !first.Typed || !errors.Is(err, busy) || !second.Typed || secondErr != nil {
		t.Errorf("Run() = %+v, %v, then %+v, %v; want both typed and only the first failing", first, err, second, secondErr)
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

		if result != (WakeResult{}) || !errors.Is(err, errKeptChanging) || terminal.Presses != 0 {
			t.Errorf("Run() = %+v, %v after %d presses, want it given up on with none", result, err, terminal.Presses)
		}
	})
}

// restless is a terminal that changed each time ng is about to type.
type restless struct{ *agenttest.Terminal }

func (restless) Press(context.Context, string, ng.Pane, ng.Keys) (bool, error) { return false, nil }
