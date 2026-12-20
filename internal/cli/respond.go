package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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
// An error among them fails the command with stopped, which only sets the exit code, because the diagnostic already says what went wrong.
func respondDiagnosed(cmd *cobra.Command, runErr error, diagnostics []ng.Diagnostic, stopped error, write func(out io.Writer) error) error {
	if runErr == nil && ng.Stopped(diagnostics) {
		runErr = stopped
	}
	return respond(cmd, runErr, len(diagnostics) > 0, write)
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

// askerAs is ask as the asker interface a use case takes, and a nil interface when ask is nil, because a nil pointer in an interface is not nil.
func askerAs[A any](ask *terminalAsker) A {
	var none A
	if ask == nil {
		return none
	}
	asker, ok := any(ask).(A)
	if !ok {
		panic(fmt.Sprintf("the terminal asker is not a %T", &none))
	}
	return asker
}

// arg is the argument at i, or empty when the command was given fewer, for a use case that asks for what is missing.
func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func commandName(cmd *cobra.Command) string {
	return strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
}

// writeAfterQuestions prints text after what ask put on the screen, with a blank line between, as every paragraph is.
// ask is nil when nothing was asked.
func writeAfterQuestions(out io.Writer, ask *terminalAsker, text string) error {
	if ask == nil || text == "" {
		return writeText(out, text)
	}
	return ask.paragraph(text)
}

func writeText(out io.Writer, text string) error {
	_, err := io.WriteString(out, text)
	return err //nolint:wrapcheck // the caller says what was being printed
}

// writeTable prints rows of tab-separated cells, each column as wide as its widest cell.
func writeTable(out io.Writer, rows string) error {
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := io.WriteString(table, rows); err != nil {
		return err //nolint:wrapcheck // the caller says what was being printed
	}
	return table.Flush() //nolint:wrapcheck // the caller says what was being printed
}

// writeDiagnostic shows a problem as its summary, then its detail and fix indented beneath it.
func writeDiagnostic(text *strings.Builder, d ng.Diagnostic) {
	text.WriteString(d.Summary + "\n  " + d.Detail + "\n")
	if d.Fix != "" {
		text.WriteString("  Fix: " + d.Fix + "\n")
	}
}

func writeDiagnostics(text *strings.Builder, diagnostics []ng.Diagnostic) {
	for _, d := range diagnostics {
		writeDiagnostic(text, d)
	}
}

// agentJSON is how JSON names an agent and its container.
type agentJSON struct {
	ng.Agent
	Container string `json:"container"`
}

// newAgentJSON leaves the container empty for a name ng refused, which finds no agent.
func newAgentJSON(a ng.Agent) agentJSON {
	view := agentJSON{Agent: a}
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
