package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// errCheckFoundWork ends `setup --check` with its own exit code; the checklist already said what is open.
var errCheckFoundWork = errors.New("setup --check found work to do")

func newSetupCommand(s setup.Setup) *cobra.Command {
	var check, asJSON bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Ready this Mac for ng",
		Long: "Ready this Mac for ng.\n\n" +
			"Setup looks for the programs ng needs and writes ng's default config file.\n" +
			"It never installs anything: for each open item it prints the command that fixes it, when it knows one.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := s.Run(cmd.Context(), setup.Input{Check: check})
			if err != nil {
				return fmt.Errorf("setup: %w", err)
			}
			render := writeSetupText
			if asJSON {
				render = writeSetupJSON
			}
			if err := render(cmd.OutOrStdout(), result); err != nil {
				return fmt.Errorf("print setup: %w", err)
			}
			open := len(ng.OpenChecks(result.Left))
			switch {
			case open == 0:
				return nil
			case check:
				return errCheckFoundWork
			default:
				return fmt.Errorf("setup is not finished: %d of %d checks still open", open, len(result.Left))
			}
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Report what is open and change nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func writeSetupText(out io.Writer, result setup.Result) error {
	var text strings.Builder
	writeChecklist(&text, result.Found)

	for _, action := range result.Applied {
		if action == ng.WriteDefaultConfig {
			text.WriteString("\nWrote " + result.Config.Path + "\n")
		}
	}
	wasOpen := ng.OpenChecks(result.Found)
	var fixed []ng.Check
	for _, check := range result.Left {
		if check.State == ng.CheckOK && slices.ContainsFunc(wasOpen, func(open ng.Check) bool { return open.Name == check.Name }) {
			fixed = append(fixed, check)
		}
	}
	writeChecklist(&text, fixed)

	open := ng.OpenChecks(result.Left)
	for _, check := range open {
		d := check.Diagnostic
		text.WriteString("\n" + d.Summary + "\n  " + d.Detail + "\n")
		if d.Fix != "" {
			text.WriteString("  Fix: " + d.Fix + "\n")
		}
	}
	if len(open) == 0 {
		text.WriteString("\nReady.\n")
	}
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

func writeChecklist(text *strings.Builder, checks []ng.Check) {
	width := 0
	for _, check := range checks {
		width = max(width, len(check.Name))
	}
	for _, check := range checks {
		if check.State == ng.CheckOK {
			text.WriteString("  ✅ " + check.Name + "\n")
			continue
		}
		fmt.Fprintf(text, "  ❌ %-*s   %s\n", width, check.Name, check.State)
	}
}

type setupJSON struct {
	Ready   bool             `json:"ready"`
	Applied []ng.SetupAction `json:"applied"`
	Checks  []checkJSON      `json:"checks"`
}

type checkJSON struct {
	Name       string          `json:"name"`
	State      ng.CheckState   `json:"state"`
	Diagnostic *diagnosticJSON `json:"diagnostic,omitempty"`
}

type diagnosticJSON struct {
	Severity ng.Severity `json:"severity"`
	Reason   ng.Reason   `json:"reason"`
	Summary  string      `json:"summary"`
	Detail   string      `json:"detail"`
	Fix      string      `json:"fix"`
}

func writeSetupJSON(out io.Writer, result setup.Result) error {
	view := setupJSON{
		Ready:   len(ng.OpenChecks(result.Left)) == 0,
		Applied: append([]ng.SetupAction{}, result.Applied...),
		Checks:  make([]checkJSON, 0, len(result.Left)),
	}
	for _, check := range result.Left {
		item := checkJSON{Name: check.Name, State: check.State}
		if check.State != ng.CheckOK {
			d := check.Diagnostic
			item.Diagnostic = &diagnosticJSON{Severity: d.Severity, Reason: d.Reason, Summary: d.Summary, Detail: d.Detail, Fix: d.Fix}
		}
		view.Checks = append(view.Checks, item)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	// A fix such as "a && b" must stay a command the user can copy.
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
