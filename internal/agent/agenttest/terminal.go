package agenttest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Terminal is the terminal of one agent on the fake harness, which shows its prompt after ngtest.PromptEdge, as waking the agent sees it.
type Terminal struct {
	mu sync.Mutex
	// State is what the harness signals, and Typed what its prompt holds.
	State ng.AgentState
	Typed string
	// Stashed is the one draft the harness's stash holds. Its key swaps it with nothing typed, or overwrites it, and sending a prompt brings it back.
	Stashed string
	// Hidden means something else takes the prompt's place on the screen.
	Hidden bool
	// Scrolled means the terminal shows its history, and Attached that someone is attached.
	Scrolled, Attached bool
	// FullScreen means the harness draws on the alternate screen.
	FullScreen bool
	// Undrawn is what the user typed that the harness, being busy, does not show yet. Keying is how many looks find someone pressing keys, after which it is shown.
	Undrawn string
	Keying  int
	// Frozen means the harness draws nothing more, so Undrawn stays unseen.
	Frozen bool
	// Secret is a secret ng gave the agent.
	Secret string
	// BeforeEnter runs once, with the terminal as it is after ng's last look and before its enter, as a user or the harness gets in between.
	BeforeEnter func(*Terminal)
	// Draws is how many looks a harness takes to show what was typed.
	Draws int
	// EnterErr is what pressing enter fails with once it was pressed, as a Docker that answers too late does.
	EnterErr error
	// PaneErr is what every look fails with, and MarkErr what telling the hub does.
	PaneErr, MarkErr error
	// Sent is each prompt sent, Presses how often ng typed something that reached the terminal, and Told each wake the hub was told of.
	Sent    []string
	Presses int
	Told    []ng.PendingMessages
	undrawn int
}

// mark changes with each key and each change of state, as the real one does.
func (t *Terminal) mark() string { return fmt.Sprint(len(t.Typed), len(t.Undrawn), t.State) }

// Pane says how the terminal stands, or PaneErr.
func (t *Terminal) Pane(context.Context, string) (ng.Pane, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Keying > 0 {
		t.Keying--
		return ng.Pane{Mark: t.mark(), Attached: true}, t.PaneErr
	}
	if !t.Frozen {
		t.Typed, t.Undrawn = t.Typed+t.Undrawn, ""
	}
	return ng.Pane{Mark: t.mark(), Scrolled: t.Scrolled, Attached: t.Attached, FullScreen: t.FullScreen, Idle: time.Hour}, t.PaneErr
}

// Activity is State.
func (t *Terminal) Activity(context.Context, string) (ng.Activity, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return ng.Activity{State: t.State}, nil
}

// Screen shows the prompt, unless it is Hidden, once the harness has drawn it.
func (t *Terminal) Screen(context.Context, string, ng.ScreenLook) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.Hidden:
		return "Tea or coffee?", nil
	case t.undrawn > 0:
		t.undrawn--
		return ngtest.PromptEdge, nil
	}
	if t.Stashed != "" {
		return ngtest.PromptEdge + t.Typed + "\n" + ngtest.Stashed, nil
	}
	return ngtest.PromptEdge + t.Typed, nil
}

// Press types keys, unless the terminal is not as seen says.
func (t *Terminal) Press(_ context.Context, _ string, seen ng.Pane, keys ...ng.Keys) (bool, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if keys[len(keys)-1].Key == ng.KeyEnter && t.BeforeEnter != nil {
		between := t.BeforeEnter
		t.BeforeEnter = nil
		between(t)
	}
	if seen.Idle == 0 {
		panic("ng typed while someone pressed keys")
	}
	if seen.Mark != t.mark() {
		return false, nil
	}
	t.Presses++
	for _, key := range keys {
		if err := t.press(key); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (t *Terminal) press(keys ng.Keys) error {
	switch keys.Key {
	case ng.KeyEnter:
		t.Sent, t.Typed = append(t.Sent, t.Typed+t.Undrawn), t.Stashed
		t.Stashed, t.Undrawn = "", ""
		return t.EnterErr
	case ng.KeyStash:
		if typed := t.Typed + t.Undrawn; typed != "" {
			t.Stashed, t.Typed, t.Undrawn = typed, "", ""
		} else {
			t.Typed, t.Stashed = t.Stashed, ""
		}
	case ng.KeyBackspace:
		t.Typed = t.Typed[:max(0, len(t.Typed)-keys.Times)]
	default:
		t.Typed += strings.ReplaceAll(keys.Text, "\n", " ")
		t.undrawn = t.Draws
	}
	return nil
}

// LeaveHistory shows the prompt again.
func (t *Terminal) LeaveHistory(context.Context, string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Scrolled = false
	return nil
}

// GivenSecrets is Secret.
func (t *Terminal) GivenSecrets(context.Context, string, []string) ([]ng.Secret, error) {
	return []ng.Secret{ng.NewSecret(t.Secret)}, nil
}

// MarkWoken keeps the wake in Told, or fails with MarkErr.
func (t *Terminal) MarkWoken(_ context.Context, _ ng.Hub, target string, newest int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.MarkErr != nil {
		return t.MarkErr
	}
	t.Told = append(t.Told, ng.PendingMessages{Target: target, Newest: newest})
	return nil
}

// Change edits the terminal while something looks at it, as the user or the harness does.
func (t *Terminal) Change(edit func(*Terminal)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	edit(t)
}
