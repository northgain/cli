package docker

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// Docker holds back the first key of its detach keys, so they must be keys no harness uses.
	// The screen keeps ng.LeaveKey for itself, so no key it passes on is one.
	detachKeys       = "ctrl-^,ctrl-^"
	screenDetachKeys = ng.LeaveKey + "," + ng.LeaveKey
	// attachTerm is a terminal every ng-base knows, with the colours a harness draws in.
	attachTerm = "xterm-256color"
	pkillPath  = "/usr/bin/pkill"
	// mostDetaching bounds the clean-up after an attach that was cut short, which quitting ng waits for.
	mostDetaching = 2 * time.Second
	detachAgain   = 100 * time.Millisecond
)

// Terminal is a terminal an agent's harness can be shown on.
type Terminal struct {
	runner    runner
	files     command.Terminal
	onScreen  bool
	fullColor bool
}

// NewTerminal returns the user's terminal, whose files are files, which attaches through r and shows full colour if fullColor.
func NewTerminal(r runner, files command.Terminal, fullColor bool) Terminal {
	return Terminal{runner: r, files: files, fullColor: fullColor}
}

// NewScreenTerminal returns a terminal the screen opened, on which the wheel scrolls what a harness has said and ng.BackToLive ends that.
// It shows full colour, since the screen brings it down to what the user's terminal shows.
func NewScreenTerminal(r runner, file *os.File) Terminal {
	return Terminal{runner: r, files: command.Terminal{In: file, Out: file, Own: true}, onScreen: true, fullColor: true}
}

// Attach shows the harness in container on the terminal, as the agent, until the user detaches, the harness quits or ctx ends.
func (t Terminal) Attach(ctx context.Context, container string) error {
	keys := detachKeys
	if t.onScreen {
		keys = screenDetachKeys
	}
	flags := []string{"--interactive", "--tty", "--detach-keys", keys, "--env", "TERM=" + attachTerm}
	// Docker leaves tmux attached in the container when its client dies, so a shell with a name of its own stands over it, to be found by.
	name := "ng-attach-" + rand.Text()
	attach := slices.Concat([]string{shPath, "-c", `"$@"; exit $?`, name, tmuxPath}, t.colors(), t.settings(), []string{"attach-session", "-t", harnessSession})
	result, err := t.runner.RunWithOptions(ctx, command.Options{Terminal: t.files}, "docker", asAgentWith(flags, container, attach...)...)
	if ctx.Err() != nil {
		t.detach(ctx, container, name)
	}
	if err != nil {
		return fmt.Errorf("show the harness of %s: %w", container, result.Explain(err))
	}
	return nil
}

// colors is the flags that tell tmux the colours the terminal shows. Told nothing of TERM=xterm-256color, it brings the harness's full colour down to 256.
func (t Terminal) colors() []string {
	if !t.fullColor {
		return nil
	}
	return []string{"-T", "RGB"}
}

// settings is tmux commands. The agent's session keeps what they set, so each attach says all that it needs.
func (t Terminal) settings() []string {
	// The last attach may have left the session in its history, where tmux takes keys for itself.
	commands := []string{"copy-mode", "-q", "-t", harnessPane, ";"}
	if !t.onScreen {
		return append(commands, "set-option", "-t", harnessPane, "mouse", "off", ";")
	}
	const key = "User0"
	commands = append(commands,
		"set-option", "-s", "user-keys[0]", ng.BackToLive, ";",
		// Bound to nothing of note, or the harness would be sent it when there is no history to leave.
		"bind-key", "-n", key, "set-option", "-s", "-q", "@ng-live", "1", ";",
		// With its mouse on, tmux answers a right click with a menu that can kill the harness.
		"unbind-key", "-q", "-n", "MouseDown3Pane", ";", "unbind-key", "-q", "-n", "M-MouseDown3Pane", ";",
	)
	for _, table := range []string{"copy-mode", "copy-mode-vi"} {
		commands = append(commands, "bind-key", "-T", table, key, "send-keys", "-X", "cancel", ";")
	}
	return append(commands, "set-option", "-t", harnessPane, "mouse", "on", ";")
}

// detach ends the shell called name, and the hangup of its terminal ends tmux's client with it. The harness runs on.
func (t Terminal) detach(ctx context.Context, container, name string) {
	detaching, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostDetaching)
	defer cancel()
	for {
		result, err := t.runner.Run(detaching, "docker", asAgent(container, pkillPath, "-HUP", "-f", name)...)
		// Docker may start the shell only after its client died. pkill finding none says nothing, where Docker failing does.
		var exit *command.ExitError
		if !errors.As(err, &exit) || exit.Code != 1 || result.Stderr != "" {
			return
		}
		select {
		case <-detaching.Done():
			return
		case <-time.After(detachAgain):
		}
	}
}
