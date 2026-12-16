// Package command starts processes.
package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// ErrNotFound says the program is not on PATH.
var ErrNotFound = errors.New("not found on PATH")

const (
	// A child that leaves a grandchild holding its pipes would otherwise keep a cancelled Run waiting.
	waitDelay = 5 * time.Second
	// A chatty child must not grow ng without limit.
	maxCapture = 1 << 20
)

// Result is what a finished process wrote.
type Result struct {
	Stdout string
	Stderr string
}

// Complaint is why the process failed in its own words: the first line it wrote to stderr, or failure when it wrote none.
func (r Result) Complaint(failure error) string {
	first, _, _ := strings.Cut(strings.TrimSpace(r.Stderr), "\n")
	if first = strings.TrimSpace(first); first != "" {
		return first
	}
	return failure.Error()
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

// Run waits for the process and returns the first mebibyte of each stream it wrote, also when it failed.
// The error is ErrNotFound when the program is missing, and an *ExitError when it exited non-zero.
func (Runner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	return run(ctx, nil, name, args)
}

// RunWithInput is Run with input written to the process's standard input, which is how a secret reaches it.
func (Runner) RunWithInput(ctx context.Context, input string, name string, args ...string) (Result, error) {
	return run(ctx, strings.NewReader(input), name, args)
}

func run(ctx context.Context, stdin io.Reader, name string, args []string) (Result, error) {
	var stdout, stderr capture
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay

	err := cmd.Run()
	result := Result{Stdout: stdout.kept.String(), Stderr: stderr.kept.String()}

	return result, failure(name, err, ctx.Err())
}

// failure says why a process did not succeed, in the errors every caller of Runner checks for.
// cancelled is the context's error when the context ended the process, and outranks how it exited.
func failure(name string, err, cancelled error) error {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case cancelled != nil:
		return fmt.Errorf("run %s: %w", name, cancelled)
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("run %s: %w", name, ErrNotFound)
	case errors.As(err, &exit):
		return &ExitError{Name: name, Code: exit.ExitCode()}
	default:
		return fmt.Errorf("run %s: %w", name, err)
	}
}

type capture struct {
	kept bytes.Buffer
}

// Write accepts everything, so the child never blocks or fails on a full pipe, and keeps only what fits.
func (c *capture) Write(p []byte) (int, error) {
	if room := maxCapture - c.kept.Len(); room > 0 {
		c.kept.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
