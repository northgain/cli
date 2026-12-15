// Package command starts processes.
package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ErrNotFound says the program is not on PATH.
var ErrNotFound = errors.New("not found on PATH")

// A child that leaves a grandchild holding its pipes would otherwise keep a cancelled Run waiting.
const waitDelay = 5 * time.Second

// Result is what a finished process wrote.
type Result struct {
	Stdout string
	Stderr string
}

// Complaint is the first line the process wrote to stderr, which is where a tool says why it failed.
func (r Result) Complaint() string {
	first, _, _ := strings.Cut(strings.TrimSpace(r.Stderr), "\n")
	return strings.TrimSpace(first)
}

// ExitError says a process ran and exited with a status other than zero.
type ExitError struct {
	Name string
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%s exited with status %d", e.Name, e.Code)
}

// Runner starts processes that die with ctx.
type Runner struct{}

// Run waits for the process and returns what it wrote, also when it failed.
// The error is ErrNotFound when the program is missing, and an *ExitError when it exited non-zero.
func (Runner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay

	err := cmd.Run()
	result := Result{Stdout: stdout.String(), Stderr: stderr.String()}

	var exit *exec.ExitError
	switch {
	case err == nil:
		return result, nil
	case ctx.Err() != nil:
		return result, fmt.Errorf("run %s: %w", name, ctx.Err())
	case errors.Is(err, exec.ErrNotFound):
		return result, fmt.Errorf("run %s: %w", name, ErrNotFound)
	case errors.As(err, &exit):
		return result, &ExitError{Name: name, Code: exit.ExitCode()}
	default:
		return result, fmt.Errorf("run %s: %w", name, err)
	}
}
