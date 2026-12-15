package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

// Terminal is a running process whose input, output and errors are one pseudo-terminal.
// Read to io.EOF, then call Wait; an unread process can wait forever on a full terminal.
type Terminal struct {
	// Wait must tell a process the context killed from one that failed by itself.
	ctx    context.Context
	name   string
	cmd    *exec.Cmd
	master *os.File
}

// StartTerminal starts the process on a new pseudo-terminal and returns without waiting for it.
// The error is ErrNotFound when the program is missing.
func (Runner) StartTerminal(ctx context.Context, name string, args ...string) (*Terminal, error) {
	master, slave, err := pty.Open()
	if err != nil {
		return nil, fmt.Errorf("open a pseudo-terminal for %s: %w", name, err)
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	// A grandchild that holds the terminal open would otherwise keep a reader waiting after the kill.
	cmd.Cancel = func() error {
		return errors.Join(cmd.Process.Kill(), master.Close())
	}

	err = cmd.Start()
	// The child holds its own copy, and ours would keep Read from ever seeing the end.
	_ = slave.Close() //nolint:errcheck // nothing was written through this copy
	if err != nil {
		_ = master.Close() //nolint:errcheck // the start error is the one worth reporting
		return nil, failure(ctx, name, err)
	}
	return &Terminal{ctx: ctx, name: name, cmd: cmd, master: master}, nil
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
	return failure(t.ctx, t.name, err)
}
