// Package cli holds ng's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
)

const (
	exitOK        = 0
	exitError     = 1
	exitCancelled = 130
)

const usage = `usage: ng <command>

commands:
  version   print the version of ng`

type command func(ctx context.Context, stdout io.Writer) error

// Run executes the command named by args and returns the process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	commands := map[string]command{
		"version": func(_ context.Context, stdout io.Writer) error { return printVersion(stdout, version) },
	}
	if len(args) != 1 {
		return fail(stderr, usage)
	}
	run, ok := commands[args[0]]
	if !ok {
		return fail(stderr, usage)
	}
	return exitCode(run(ctx, stdout), stderr)
}

func printVersion(stdout io.Writer, version string) error {
	if _, err := fmt.Fprintf(stdout, "ng %s\n", version); err != nil {
		return fmt.Errorf("print version: %w", err)
	}
	return nil
}

func exitCode(err error, stderr io.Writer) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, context.Canceled):
		return exitCancelled
	default:
		return fail(stderr, "ng: "+err.Error())
	}
}

func fail(stderr io.Writer, message string) int {
	_, _ = fmt.Fprintln(stderr, message) //nolint:errcheck // a failed write to stderr has nowhere left to be reported
	return exitError
}
