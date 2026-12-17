package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// errCheckFoundWork ends `setup --check` with its own exit code; the checklist already said what is open.
var errCheckFoundWork = errors.New("setup --check found work to do")

func newSetupCommand(s setup.Setup, harnesses harnessCases, color bool, terminal *os.File) *cobra.Command {
	var check, asJSON bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Ready this Mac for ng",
		Long: "Ready this Mac for ng.\n\n" +
			"Setup looks for the programs ng needs, writes ng's default config file, and on a terminal asks you to add a harness and log in to it.\n" +
			"It never installs anything: for each open item it prints the command that fixes it, when it knows one.\n" +
			"On a terminal it then offers a menu to manage harnesses, and looks again once you pick Done.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := setup.Input{Check: check}
			var ask *terminalAsker
			// JSON is for a program, which cannot answer a question.
			if terminal != nil && !check && !asJSON {
				ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
				in.Ask = ask
			}
			result, err := s.Run(cmd.Context(), in)
			if err != nil {
				return fmt.Errorf("setup: %w", err)
			}
			write := writeSetupJSON
			if !asJSON {
				shown := ask != nil && ask.shown
				write = func(out io.Writer, result setup.Result) error { return writeSetupText(out, result, color, shown) }
			}
			if err := write(cmd.OutOrStdout(), result); err != nil {
				return fmt.Errorf("print setup: %w", err)
			}
			if ask != nil {
				// The checklist went to the same screen, so the menu starts after a blank line.
				ask.wrote = true
				if result, err = runSetupMenu(cmd.Context(), s, setupMenu{ask: ask, harnesses: harnesses}, result); err != nil {
					return err
				}
			}
			open := len(ng.OpenChecks(result.Left))
			switch {
			case open == 0:
				return nil
			// Without a terminal nothing could be asked, so what is open is work for the caller, as with --check.
			case check || ask == nil:
				return errCheckFoundWork
			default:
				return fmt.Errorf("setup is not finished: %d of %d checks still open", open, len(result.Left))
			}
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Report what is open and change nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

// runSetupMenu runs the menu, then looks again, so the exit code says how the menu left things.
// The checklist is printed again only when the second look differs from the first.
func runSetupMenu(ctx context.Context, s setup.Setup, menu setupMenu, first setup.Result) (setup.Result, error) {
	if err := menu.run(ctx); err != nil {
		return setup.Result{}, fmt.Errorf("setup: %w", err)
	}
	again, err := s.Run(ctx, setup.Input{Check: true})
	if err != nil {
		return setup.Result{}, fmt.Errorf("setup: %w", err)
	}
	if sameChecks(first.Left, again.Left) {
		return again, nil
	}
	if err := menu.ask.write("\n"); err != nil {
		return setup.Result{}, fmt.Errorf("print setup: %w", err)
	}
	if err := writeSetupText(menu.ask.out, setup.Result{Found: again.Left, Left: again.Left}, menu.ask.color, false); err != nil {
		return setup.Result{}, fmt.Errorf("print setup: %w", err)
	}
	return again, nil
}

// sameChecks leaves out Wrote, which says what the first run did and which a second look never repeats.
func sameChecks(a, b []ng.Check) bool {
	return slices.EqualFunc(a, b, func(x, y ng.Check) bool {
		return x.Name == y.Name && x.Group == y.Group && x.State == y.State && slices.Equal(x.LoggedIn, y.LoggedIn) &&
			x.Diagnostic == y.Diagnostic
	})
}

// writeSetupText prints the checklist as found, unless shown says it was printed before the first question.
func writeSetupText(out io.Writer, result setup.Result, color, shown bool) error {
	var text strings.Builder
	if !shown {
		writeChecklist(&text, result.Found, color)
	}

	if slices.Contains(result.Applied, ng.Login) {
		text.WriteString("\nSaved the login in the Keychain.\n")
	}
	var fixed []ng.Check
	for _, check := range result.Left {
		if check.State == ng.CheckOK && !wasOK(result.Found, check) {
			fixed = append(fixed, check)
		}
	}
	writeChecklist(&text, fixed, color)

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

// wasOK reports whether check was already ok in found. A harness added in this run was not in found at all.
func wasOK(found []ng.Check, check ng.Check) bool {
	return slices.ContainsFunc(found, func(before ng.Check) bool {
		return before.Name == check.Name && before.Group == check.Group && before.State == ng.CheckOK
	})
}

func writeChecklist(text *strings.Builder, checks []ng.Check, color bool) {
	widths := map[string]int{}
	for _, check := range checks {
		widths[check.Group] = max(widths[check.Group], len(check.Name))
	}
	group := ""
	for _, check := range checks {
		indent := "  "
		if check.Group != "" {
			if check.Group != group {
				text.WriteString("  " + check.Group + "\n")
			}
			indent = "    "
		}
		group = check.Group
		width := widths[check.Group]
		switch {
		case check.State != ng.CheckOK:
			fmt.Fprintf(text, "%s%s %-*s   %s\n", indent, paint("✗", red, color), width, check.Name, check.State)
		case check.Wrote != "":
			fmt.Fprintf(text, "%s%s %-*s   wrote %s\n", indent, paint("✓", green, color), width, check.Name, check.Wrote)
		case len(check.LoggedIn) > 0:
			fmt.Fprintf(text, "%s%s %-*s   logged in to %s\n", indent, paint("✓", green, color), width, check.Name, strings.Join(check.LoggedIn, ", "))
		default:
			text.WriteString(indent + paint("✓", green, color) + " " + check.Name + "\n")
		}
	}
}

type setupJSON struct {
	Ready   bool             `json:"ready"`
	Applied []ng.SetupAction `json:"applied"`
	Checks  []checkJSON      `json:"checks"`
}

type checkJSON struct {
	Name       string         `json:"name"`
	Group      string         `json:"group,omitempty"`
	State      ng.CheckState  `json:"state"`
	LoggedIn   []string       `json:"logged_in,omitempty"`
	Wrote      string         `json:"wrote,omitempty"`
	Diagnostic *ng.Diagnostic `json:"diagnostic,omitempty"`
}

func writeSetupJSON(out io.Writer, result setup.Result) error {
	view := setupJSON{
		Ready:   len(ng.OpenChecks(result.Left)) == 0,
		Applied: append([]ng.SetupAction{}, result.Applied...),
		Checks:  make([]checkJSON, 0, len(result.Left)),
	}
	for _, check := range result.Left {
		item := checkJSON{Name: check.Name, Group: check.Group, State: check.State, LoggedIn: check.LoggedIn, Wrote: check.Wrote}
		if check.State != ng.CheckOK {
			item.Diagnostic = &check.Diagnostic
		}
		view.Checks = append(view.Checks, item)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	// A fix such as "a && b" must stay a command the user can copy.
	encoder.SetEscapeHTML(false)
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
