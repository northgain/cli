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
	tests := []struct {
		name  string
		on    func(runner, command.Terminal) Terminal
		keys  string
		setUp []string
	}{
		{name: "the user's terminal keeps its mouse", on: NewTerminal, keys: "ctrl-^,ctrl-^", setUp: []string{"set-option", "-t", "=agent:", "mouse", "off", ";"}},
		{name: "one the screen opened scrolls with the wheel", on: NewScreenTerminal, keys: "ctrl-],ctrl-]", setUp: []string{
			"set-option", "-s", "user-keys[0]", "\x1b[9143~", ";",
			"bind-key", "-n", "User0", "set-option", "-s", "-q", "@ng-live", "1", ";",
			"unbind-key", "-q", "-n", "MouseDown3Pane", ";", "unbind-key", "-q", "-n", "M-MouseDown3Pane", ";",
			"bind-key", "-T", "copy-mode", "User0", "send-keys", "-X", "cancel", ";",
			"bind-key", "-T", "copy-mode-vi", "User0", "send-keys", "-X", "cancel", ";",
			"set-option", "-t", "=agent:", "mouse", "on", ";",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := terminalFiles(t)
			runner := &commandtest.Runner{}

			err := tt.on(runner, files).Attach(t.Context(), "ng-scratch")

			if err != nil || len(runner.Calls) != 1 {
				t.Fatalf("Attach = %v after %q, want no error and only the attach", err, runner.Commands())
			}
			want := slices.Concat([]string{
				"docker", "container", "exec", "--user", "agent", "--interactive", "--tty", "--detach-keys", tt.keys,
				"--env", "TERM=xterm-256color", "ng-scratch", "/bin/sh", "-c", `"$@"; exit $?`, attachName(t, runner.Calls[0]),
				"/usr/bin/tmux", "copy-mode", "-q", "-t", "=agent:", ";",
			}, tt.setUp, []string{"attach-session", "-t", "=agent"})
			if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
			if runner.Calls[0].Options.Terminal != files {
				t.Errorf("the terminal handed to docker is %+v, want %+v", runner.Calls[0].Options.Terminal, files)
			}
		})
	}
}

// attachName is the name an attach gave the shell that stands over it.
func attachName(t *testing.T, attach commandtest.Call) string {
	t.Helper()
	at := slices.IndexFunc(attach.Args, func(arg string) bool { return strings.HasPrefix(arg, "ng-attach-") })
	if at < 0 {
		t.Fatalf("ran %q, want a named shell", attach.Args)
	}
	return attach.Args[at]
}

func TestAttach_CutShortDetachesTmuxInTheContainerToo(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	runner := &commandtest.Runner{}
	runner.Reply = func(commandtest.Call) (command.Result, error) {
		cancel()
		return command.Result{}, ctx.Err()
	}

	err := NewTerminal(runner, terminalFiles(t)).Attach(ctx, "ng-scratch")

	if !errors.Is(err, context.Canceled) || len(runner.Calls) != 2 {
		t.Fatalf("Attach = %v after %q, want it cancelled and a second command", err, runner.Commands())
	}
	name := attachName(t, runner.Calls[0])
	want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/pkill", "-HUP", "-f", name}
	if got := runner.Calls[1].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestAttach_FailureSaysWhyInDockersWords(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "Error response from daemon: container is not running\n"}, &command.ExitError{Name: "docker", Code: 1})}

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
