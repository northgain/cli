// Package cli holds ng's commands.
package cli

import (
	"context"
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

// Run executes the command named by args and returns the process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	if ctx.Err() != nil {
		return exitCancelled
	}
	if len(args) == 1 && args[0] == "version" {
		if _, err := fmt.Fprintf(stdout, "ng %s\n", version); err != nil {
			return exitError
		}
		return exitOK
	}
	_, _ = fmt.Fprintln(stderr, usage) //nolint:errcheck // a failed write to stderr has nowhere left to be reported
	return exitError
}
