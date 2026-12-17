package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

// commandError is what a command returns for its use case's error: a bad name is misuse, and a question with no one to ask exits 2.
// Any other error is named for the command, as in "harness rm: ...".
func commandError(cmd *cobra.Command, err error, asJSON bool) error {
	name := commandName(cmd)
	var bad setup.NameError
	switch {
	case errors.As(err, &bad):
		return usageError{command: cmd.CommandPath(), err: bad}
	case errors.Is(err, setup.ErrNoOneToAsk) && asJSON:
		return needsYesError{command: name + " --json"}
	case errors.Is(err, setup.ErrNoOneToAsk) && cmd.Flags().Lookup("yes") != nil:
		return needsTerminalError{command: name, or: "pass --yes"}
	case errors.Is(err, setup.ErrNoOneToAsk):
		return needsTerminalError{command: name}
	}
	return fmt.Errorf("%s: %w", name, err)
}

// printThenReturn prints what the run did, which a run that failed part way also has, then returns the run's error.
func printThenReturn(cmd *cobra.Command, runErr error, asJSON bool, write func(out io.Writer) error) error {
	if err := write(cmd.OutOrStdout()); err != nil {
		return fmt.Errorf("print %s: %w", commandName(cmd), errors.Join(err, runErr))
	}
	if runErr != nil {
		return commandError(cmd, runErr, asJSON)
	}
	return nil
}

// commandName is the command as the user typed it, without the leading ng.
func commandName(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

// writeJSON prints view indented, and leaves & < > as they are, so a fix such as "a && b" stays a command the user can copy.
func writeJSON(out io.Writer, view any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
