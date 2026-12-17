package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// commandError is what a command returns for its use case's error: a bad name is misuse, and a question with no one to ask exits 2.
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

// respond prints what a run did, then returns its error, so a run that stopped part way still tells the user what it changed.
// A run that failed before doing anything prints nothing.
func respond(cmd *cobra.Command, runErr error, didSomething, asJSON bool, write func(out io.Writer) error) error {
	if runErr != nil && !didSomething {
		return commandError(cmd, runErr, asJSON)
	}
	if err := write(cmd.OutOrStdout()); err != nil {
		return fmt.Errorf("print %s: %w", commandName(cmd), errors.Join(err, runErr))
	}
	if runErr != nil {
		return commandError(cmd, runErr, asJSON)
	}
	return nil
}

// screen is where ng draws: whether it wants colour, and the terminal a question is asked on, nil when there is none.
type screen struct {
	color    bool
	terminal *os.File
}

// askerFor is nil with no terminal, and with --json, because JSON is for a program, which cannot answer a question.
func askerFor(cmd *cobra.Command, s screen, asJSON bool) *terminalAsker {
	if s.terminal == nil || asJSON {
		return nil
	}
	return &terminalAsker{in: s.terminal, out: cmd.OutOrStdout(), color: s.color}
}

func commandName(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

func writeText(out io.Writer, text string) error {
	_, err := io.WriteString(out, text)
	return err //nolint:wrapcheck // the caller says what was being printed
}

// writeDiagnostic shows a problem as its summary, then its detail and fix indented beneath it.
func writeDiagnostic(text *strings.Builder, d ng.Diagnostic) {
	text.WriteString(d.Summary + "\n  " + d.Detail + "\n")
	if d.Fix != "" {
		text.WriteString("  Fix: " + d.Fix + "\n")
	}
}

// writeJSON prints view indented, and leaves & < > as they are, so a fix such as "a && b" stays a command the user can copy.
func writeJSON(out io.Writer, view any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
