package docker

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

func TestAttach_HandsTheTerminalToTmuxInTheAgentsSession(t *testing.T) {
	files := terminalFiles(t)
	runner := &fakeRunner{}

	err := NewTerminal(runner, files).Attach(t.Context(), "ng-scratch")

	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"docker", "container", "exec", "--interactive", "--tty", "--detach-keys", "ctrl-^,ctrl-^",
		"--user", "agent", "--env", "TERM=xterm-256color", "ng-scratch", "/usr/bin/tmux", "attach-session", "-t", "=agent",
	}
	if !slices.Equal(runner.calls[0], want) {
		t.Errorf("ran %q, want %q", runner.calls[0], want)
	}
	if runner.opts[0].Terminal != files {
		t.Errorf("the terminal handed to docker is %+v, want %+v", runner.opts[0].Terminal, files)
	}
}

func TestAttach_FailureSaysWhyInDockersWords(t *testing.T) {
	runner := &fakeRunner{
		err:    &command.ExitError{Name: "docker", Code: 1},
		result: command.Result{Stderr: "Error response from daemon: container is not running\n"},
	}

	err := NewTerminal(runner, terminalFiles(t)).Attach(t.Context(), "ng-scratch")

	var exit *command.ExitError
	if !errors.As(err, &exit) || !strings.Contains(err.Error(), "show the harness of ng-scratch: Error response from daemon: container is not running") {
		t.Errorf("error = %v, want docker's complaint and its exit", err)
	}
}

// terminalFiles stands for the user's terminal, which a fake runner never reads or writes.
func terminalFiles(t *testing.T) command.Terminal {
	t.Helper()
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() }) //nolint:errcheck // the test is over
	return command.Terminal{In: in, Out: in}
}
