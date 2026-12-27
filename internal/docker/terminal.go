package docker

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// detachKeys is Ctrl-^ twice: Docker holds back the first key of its detach keys, so they must be keys no harness uses.
	detachKeys = "ctrl-^,ctrl-^"
	// attachTerm is a terminal every ng-base knows, with the colours a harness draws in.
	attachTerm = "xterm-256color"
	pkillPath  = "/usr/bin/pkill"
	// mostDetaching bounds the clean-up after an attach that was cut short, which quitting ng waits for.
	mostDetaching = 2 * time.Second
)

// Terminal is a terminal an agent's harness can be shown on.
type Terminal struct {
	runner runner
	files  command.Terminal
	wheel  bool
}

// NewTerminal returns the terminal whose files are files, which attaches through r.
// With wheel, tmux takes the mouse, so the wheel scrolls through what a harness that takes no mouse has said, and ng.BackToLive goes back.
// Without it the user's own terminal keeps the mouse, and selects text as it always does.
func NewTerminal(r runner, files command.Terminal, wheel bool) Terminal {
	return Terminal{runner: r, files: files, wheel: wheel}
}

// Attach shows the harness in container on the terminal, as the agent, until the user detaches, the harness quits or ctx ends.
func (t Terminal) Attach(ctx context.Context, container string) error {
	flags := []string{"--interactive", "--tty", "--detach-keys", detachKeys, "--env", "TERM=" + attachTerm}
	// Docker leaves tmux attached in the container when its client dies, so a shell with a name of its own stands over it, to be found by.
	name := "ng-attach-" + rand.Text()
	attach := slices.Concat([]string{shPath, "-c", `"$@"; exit $?`, name, tmuxPath}, t.settings(), []string{"attach-session", "-t", harnessSession})
	result, err := t.runner.RunWithOptions(ctx, command.Options{Terminal: t.files}, "docker", asAgentWith(flags, container, attach...)...)
	if ctx.Err() != nil {
		t.detach(ctx, container, name)
	}
	if err != nil {
		return fmt.Errorf("show the harness of %s: %w", container, result.Explain(err))
	}
	return nil
}

// settings is the tmux commands that set the mouse for this attach. The session keeps them, so each attach says what it needs.
func (t Terminal) settings() []string {
	if !t.wheel {
		return []string{"set-option", "-t", harnessPane, "mouse", "off", ";"}
	}
	const key = "User0"
	commands := []string{
		"set-option", "-s", "user-keys[0]", ng.BackToLive, ";",
		// Bound to nothing of note, or the harness would be sent it when there is no history to leave.
		"bind-key", "-n", key, "set-option", "-s", "-q", "@ng-live", "1", ";",
	}
	for _, table := range []string{"copy-mode", "copy-mode-vi"} {
		commands = append(commands, "bind-key", "-T", table, key, "send-keys", "-X", "cancel", ";")
	}
	return append(commands, "set-option", "-t", harnessPane, "mouse", "on", ";")
}

// detach ends the shell called name, and the hangup of its terminal ends tmux's client with it. The harness runs on.
func (t Terminal) detach(ctx context.Context, container, name string) {
	detaching, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostDetaching)
	defer cancel()
	_, _ = t.runner.Run(detaching, "docker", asAgent(container, pkillPath, "-HUP", "-f", name)...) //nolint:errcheck // a container that stopped holds no client
}
