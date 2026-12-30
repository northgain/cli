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
	userSetUp := []string{"set-option", "-t", "=agent:", "mouse", "off", ";"}
	fullColor := []string{"-T", "RGB"}
	tests := []struct {
		name string
		on   func(runner, *os.File) Terminal
		own  bool
		keys string
		// color is the flags that tell tmux the colours the terminal shows.
		color []string
		setUp []string
	}{
		{name: "the user's terminal keeps its mouse and 256 colours", on: userTerminal(false), keys: "ctrl-^,ctrl-^", setUp: userSetUp},
		{name: "the user's terminal that shows full colour gets it", on: userTerminal(true), keys: "ctrl-^,ctrl-^", color: fullColor, setUp: userSetUp},
		{name: "one the screen opened scrolls with the wheel and shows full colour", on: NewScreenTerminal, own: true, keys: "ctrl-],ctrl-]", color: fullColor, setUp: []string{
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
			file := terminalFiles(t).In
			runner := &commandtest.Runner{}

			err := tt.on(runner, file).Attach(t.Context(), "ng-scratch")

			if err != nil || len(runner.Calls) != 1 {
				t.Fatalf("Attach = %v after %q, want no error and only the attach", err, runner.Commands())
			}
			want := slices.Concat([]string{
				"docker", "container", "exec", "--user", "agent", "--interactive", "--tty", "--detach-keys", tt.keys,
				"--env", "TERM=xterm-256color", "ng-scratch", "/bin/sh", "-c", `"$@"; exit $?`, attachName(t, runner.Calls[0]),
				"/usr/bin/tmux",
			}, tt.color, []string{"copy-mode", "-q", "-t", "=agent:", ";"}, tt.setUp, []string{"attach-session", "-t", "=agent"})
			if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
			if got, want := runner.Calls[0].Options.Terminal, (command.Terminal{In: file, Out: file, Own: tt.own}); got != want {
				t.Errorf("the terminal handed to docker is %+v, want %+v", got, want)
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
	none := &command.ExitError{Name: "docker", Code: 1}
	tests := []struct {
		name string
		// detaches answers each try, and the last says there is no more to do.
		detaches []error
		says     string
	}{
		{name: "at once", detaches: []error{nil}},
		{name: "once Docker has started it", detaches: []error{none, nil}},
		{name: "unless the container is gone", detaches: []error{none}, says: "Error response from daemon: No such container"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			runner := &commandtest.Runner{}
			runner.Reply = func(commandtest.Call) (command.Result, error) {
				if tried := len(runner.Calls) - 2; tried >= 0 {
					return command.Result{Stderr: tt.says}, tt.detaches[tried]
				}
				cancel()
				return command.Result{}, ctx.Err()
			}

			err := NewTerminal(runner, terminalFiles(t), false).Attach(ctx, "ng-scratch")

			if !errors.Is(err, context.Canceled) || len(runner.Calls) != 1+len(tt.detaches) {
				t.Fatalf("Attach = %v after %q, want it cancelled and %d tries to detach", err, runner.Commands(), len(tt.detaches))
			}
			want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/pkill", "-HUP", "-f", attachName(t, runner.Calls[0])}
			for _, call := range runner.Calls[1:] {
				if got := call.Command(); !slices.Equal(got, want) {
					t.Errorf("ran %q, want %q", got, want)
				}
			}
		})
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

// userTerminal makes the user's terminal, which shows full colour or does not.
func userTerminal(fullColor bool) func(runner, *os.File) Terminal {
	return func(r runner, f *os.File) Terminal { return NewTerminal(r, command.Terminal{In: f, Out: f}, fullColor) }
}
