package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// askOn is why a command that asks questions needs a terminal.
const askOn = "to ask its questions on"

// commandError is what a command returns for its use case's error: a bad name is misuse, and a question with no one to ask exits 2.
func commandError(cmd *cobra.Command, err error) error {
	name := commandName(cmd)
	asJSON := wantsJSON(cmd)
	var bad ng.NameError
	switch {
	case errors.As(err, &bad):
		return usageError{command: cmd.CommandPath(), err: bad}
	case errors.Is(err, ng.ErrNoOneToAsk) && asJSON:
		return needsYesError{command: name + " --json"}
	case errors.Is(err, ng.ErrNoOneToAsk) && cmd.Flags().Lookup("yes") != nil:
		return needsTerminalError{command: name, use: askOn, or: "pass --yes"}
	case errors.Is(err, ng.ErrNoOneToAsk):
		return needsTerminalError{command: name, use: askOn}
	}
	return fmt.Errorf("%s: %w", name, err)
}

// respond prints what a run did, then returns its error, so a run that stopped part way still tells the user what it changed.
// A run that failed before doing anything prints nothing.
func respond(cmd *cobra.Command, runErr error, didSomething bool, write func(out io.Writer) error) error {
	if runErr != nil && !didSomething {
		return commandError(cmd, runErr)
	}
	if err := write(cmd.OutOrStdout()); err != nil {
		return fmt.Errorf("print %s: %w", commandName(cmd), errors.Join(err, runErr))
	}
	if runErr != nil {
		return commandError(cmd, runErr)
	}
	return nil
}

// respondDiagnosed is respond for a run whose problems are diagnostics.
// An error among them fails the command with stopped, a one-line error beside the diagnostics, which say why.
// A run with diagnostics did something worth printing, as did one that says didSomething.
func respondDiagnosed(cmd *cobra.Command, runErr error, didSomething bool, diagnostics []ng.Diagnostic, stopped error, write func(out io.Writer) error) error {
	if runErr == nil && ng.Stopped(diagnostics) {
		runErr = stopped
	}
	return respond(cmd, runErr, didSomething || len(diagnostics) > 0, write)
}

// screen is where ng draws: whether it wants color, and the terminal a question is asked on, nil when there is none.
type screen struct {
	color    bool
	terminal *os.File
}

// wantsJSON reports whether the command was given --json, and is false for a command that has no such flag.
func wantsJSON(cmd *cobra.Command) bool {
	flag := cmd.Flags().Lookup("json")
	return flag != nil && flag.Value.String() == "true"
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

// writeTable prints rows of tab-separated cells, each column as wide as its widest cell.
func writeTable(out io.Writer, rows string) error {
	lines, err := tableLines(rows)
	if err != nil {
		return err
	}
	return writeText(out, strings.Join(lines, ""))
}

// tableLines is the table writeTable prints, a line for each row, for a command that prints something between them.
func tableLines(rows string) ([]string, error) {
	var text strings.Builder
	table := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	if _, err := io.WriteString(table, rows); err != nil {
		return nil, err //nolint:wrapcheck // the caller says what was being printed
	}
	if err := table.Flush(); err != nil {
		return nil, err //nolint:wrapcheck // the caller says what was being printed
	}
	return slices.Collect(strings.Lines(text.String())), nil
}

// writeDiagnostic shows a problem as its summary, then its detail and fix indented beneath it.
func writeDiagnostic(text *strings.Builder, d ng.Diagnostic) {
	text.WriteString(d.Summary + "\n")
	if d.Detail != "" {
		text.WriteString("  " + d.Detail + "\n")
	}
	if d.Fix != "" {
		text.WriteString("  Fix: " + d.Fix + "\n")
	}
}

func writeDiagnostics(text *strings.Builder, diagnostics []ng.Diagnostic) {
	for _, d := range diagnostics {
		writeDiagnostic(text, d)
	}
}

// agentJSON is how JSON names an agent, its ticket and its container.
type agentJSON struct {
	ng.Agent
	// Ticket is empty for an agent started on a name.
	Ticket    string `json:"ticket"`
	Container string `json:"container"`
}

// newAgentJSON leaves the container empty for a name ng refused, which finds no agent.
func newAgentJSON(a ng.Agent) agentJSON {
	view := agentJSON{Agent: a}
	if ticket, ok := a.Ticket(); ok {
		view.Ticket = ticket.String()
	}
	if a.Target != "" {
		view.Container = a.Container()
	}
	return view
}

// orEmpty gives an empty list rather than nil, so a program reads [] and never null.
func orEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// writeJSON prints view indented, and leaves & < > as they are, so a fix such as "a && b" stays a command the user can copy.
func writeJSON(out io.Writer, view any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}

// writeIndented writes each line of lines indented by two spaces, leaving a blank line blank.
func writeIndented(text *strings.Builder, lines string) {
	for line := range strings.Lines(lines) {
		if line = strings.TrimSuffix(line, "\n"); line != "" {
			text.WriteString("  " + line)
		}
		text.WriteString("\n")
	}
}

// errNotRead ends ng logs or ng diff when the agent could not be read; the reason was already printed with its fix.
var errNotRead = errors.New("the agent was not read")
