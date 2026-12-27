package docker

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

func TestAttach_HandsTheTerminalToTmuxInTheAgentsSession(t *testing.T) {
	files := terminalFiles(t)
	runner := &commandtest.Runner{}

	err := NewTerminal(runner, files, false).Attach(t.Context(), "ng-scratch")

	if err != nil {
		t.Fatal(err)
	}
	if len(runner.Calls) != 1 {
		t.Fatalf("ran %q, want only the attach", runner.Commands())
	}
	got := runner.Calls[0].Command()
	const named = 15
	if len(got) > named {
		got[named] = strings.TrimRight(got[named], "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")
	}
	want := []string{
		"docker", "container", "exec", "--user", "agent", "--interactive", "--tty", "--detach-keys", "ctrl-^,ctrl-^",
		"--env", "TERM=xterm-256color", "ng-scratch", "/bin/sh", "-c", `"$@"; exit $?`, "ng-attach-",
		"/usr/bin/tmux", "set-option", "-t", "=agent:", "mouse", "off", ";", "attach-session", "-t", "=agent",
	}
	if !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	if runner.Calls[0].Options.Terminal != files {
		t.Errorf("the terminal handed to docker is %+v, want %+v", runner.Calls[0].Options.Terminal, files)
	}
}

func TestAttach_CutShortDetachesTmuxInTheContainerToo(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	runner := &commandtest.Runner{}
	runner.Reply = func(commandtest.Call) (command.Result, error) {
		cancel()
		return command.Result{}, ctx.Err()
	}

	err := NewTerminal(runner, terminalFiles(t), false).Attach(ctx, "ng-scratch")

	if !errors.Is(err, context.Canceled) || len(runner.Calls) != 2 {
		t.Fatalf("Attach = %v after %q, want it cancelled and a second command", err, runner.Commands())
	}
	name := runner.Calls[0].Args[14]
	want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/pkill", "-HUP", "-f", name}
	if got := runner.Calls[1].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestAttach_FailureSaysWhyInDockersWords(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "Error response from daemon: container is not running\n"}, &command.ExitError{Name: "docker", Code: 1})}

	err := NewTerminal(runner, terminalFiles(t), false).Attach(t.Context(), "ng-scratch")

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
