// Package cli holds ng's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

const (
	exitOK        = 0
	exitError     = 1
	exitCancelled = 130
)

// Run executes the command named by args and returns the process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, version string) int {
	root := newRootCommand(version)
	// Cobra reads os.Args itself when it is handed a nil slice.
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	return exitCode(root.ExecuteContext(ctx), stderr)
}

func newRootCommand(version string) *cobra.Command {
	root := &cobra.Command{
		Use:   "ng",
		Short: "NorthGain's engineering CLI",
		// Run prints every error once, in one format, and picks the exit code.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.AddCommand(newVersionCommand(version))
	return root
}

func exitCode(err error, stderr io.Writer) int {
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, context.Canceled):
		return exitCancelled
	default:
		_, _ = fmt.Fprintln(stderr, "ng: "+err.Error()) //nolint:errcheck // a failed write to stderr has nowhere left to be reported
		return exitError
	}
}
