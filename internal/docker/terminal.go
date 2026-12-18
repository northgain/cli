package docker

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// detachKeys is Ctrl-^ twice: Docker holds back the first key of its detach keys, so they must be keys no harness uses.
	detachKeys = "ctrl-^,ctrl-^"
	// attachTerm is a terminal every ng-base knows, with the colours a harness draws in.
	attachTerm = "xterm-256color"
)

// Terminal is the user's terminal, which an agent's harness can be shown on.
type Terminal struct {
	runner runner
	files  command.Terminal
}

// NewTerminal returns the terminal whose files are files, which attaches through r.
func NewTerminal(r runner, files command.Terminal) Terminal {
	return Terminal{runner: r, files: files}
}

// Attach shows the harness in container on the terminal, as the agent, until the user detaches or the harness quits.
func (t Terminal) Attach(ctx context.Context, container string) error {
	result, err := t.runner.RunWithOptions(ctx, command.Options{Terminal: t.files}, "docker",
		"container", "exec", "--interactive", "--tty", "--detach-keys", detachKeys,
		"--user", ng.AgentUser, "--env", "TERM="+attachTerm, container, tmuxPath, "attach-session", "-t", harnessSession)
	if err != nil {
		return fmt.Errorf("show the harness of %s: %w", container, result.Explain(err))
	}
	return nil
}
