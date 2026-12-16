package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/creack/pty"
)

// Terminal is a running process whose input, output and errors are one pseudo-terminal.
// Read to io.EOF, then call Wait; an unread process can wait forever on a full terminal.
type Terminal struct {
	name   string
	cmd    *exec.Cmd
	master *os.File
	// Written only by the kill, which cmd.Wait waits for, so Wait reads it without a lock.
	cancelled error
}

// A program sizes what it prints to its terminal, and one this wide never wraps a long line such as a URL.
const (
	terminalColumns = 1000
	terminalRows    = 50
)

// Unset names variables of ng's environment that a process is started without.
type Unset []string

// StartTerminal starts the process on a new pseudo-terminal and returns without waiting for it.
// The error is ErrNotFound when the program is missing.
func (Runner) StartTerminal(ctx context.Context, unset Unset, name string, args ...string) (*Terminal, error) {
	master, slave, err := pty.Open()
	if err != nil {
		return nil, fmt.Errorf("open a pseudo-terminal for %s: %w", name, err)
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: terminalRows, Cols: terminalColumns}); err != nil {
		_ = master.Close() //nolint:errcheck // the size error is the one worth reporting
		_ = slave.Close()  //nolint:errcheck // the size error is the one worth reporting
		return nil, fmt.Errorf("size the pseudo-terminal for %s: %w", name, err)
	}

	terminal := &Terminal{name: name, master: master}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = environment(cmd.Environ(), unset)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	// Setsid makes the process lead its own group, so the negative pid reaches every child still on the terminal.
	cmd.Cancel = func() error {
		terminal.cancelled = ctx.Err()
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); !errors.Is(err, syscall.ESRCH) {
			return err //nolint:wrapcheck // os/exec wraps what Cancel returns
		}
		return os.ErrProcessDone
	}

	err = cmd.Start()
	// The child holds its own copy, and ours would keep Read from ever seeing the end.
	_ = slave.Close() //nolint:errcheck // nothing was written through this copy
	if err != nil {
		_ = master.Close() //nolint:errcheck // the start error is the one worth reporting
		return nil, failure(name, err, ctx.Err())
	}
	terminal.cmd = cmd
	return terminal, nil
}

// Read returns what the process wrote, and io.EOF once it has ended and everything is read.
func (t *Terminal) Read(p []byte) (int, error) {
	n, err := t.master.Read(p)
	switch {
	case err == nil:
		return n, nil
	// Linux reports the process's end of the terminal closing as EIO, where macOS reports end of file.
	case errors.Is(err, io.EOF), errors.Is(err, syscall.EIO):
		return n, io.EOF
	default:
		return n, fmt.Errorf("read from %s: %w", t.name, err)
	}
}

// Write sends p to the process as if it were typed.
func (t *Terminal) Write(p []byte) (int, error) {
	n, err := t.master.Write(p)
	if err != nil {
		return n, fmt.Errorf("write to %s: %w", t.name, err)
	}
	return n, nil
}

// Wait waits for the process to end and closes the terminal.
// The error is an *ExitError when the process exited non-zero.
func (t *Terminal) Wait() error {
	err := t.cmd.Wait()
	_ = t.master.Close() //nolint:errcheck // the process has ended, and how it ended is what the caller needs
	// A context that ended after the process had exited by itself did not stop it.
	if state := t.cmd.ProcessState; state.Exited() {
		if state.ExitCode() == 0 {
			return nil
		}
		return &ExitError{Name: t.name, Code: state.ExitCode()}
	}
	return failure(t.name, err, t.cancelled)
}

// environment returns env without the variables unset names, and nil, which means all of ng's own, when it names none.
func environment(env []string, unset Unset) []string {
	if len(unset) == 0 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(unset, name)
	})
}
