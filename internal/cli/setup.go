package cli

import (
	"context"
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

func newSetupCommand(ready setup.Setup, repos setup.Repos, seeds setup.Shipped, scr screen) *cobra.Command {
	var check, asJSON bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Ready this Mac for ng",
		Long: "Ready this Mac for ng.\n\n" +
			"Setup looks for the programs ng needs, writes ng's default config file and the files of its agent kinds, and prints a checklist.\n" +
			"A kind file an older ng wrote is replaced with the newer one, unless it was edited.\n" +
			"It never installs anything: for each open item it prints the command that fixes it, when it knows one.\n" +
			"Harnesses are optional, so it only reports them. It makes the mirror of each added repo that has none.\n" +
			"On a terminal it then offers a menu to manage the harnesses and the repos and to install a tracker, and looks again when you pick Exit.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := ready.Run(cmd.Context(), setup.Input{Check: check})
			ask := askerFor(cmd, scr, asJSON || check)
			err = respond(cmd, err, false, func(out io.Writer) error {
				if asJSON {
					return writeSetupJSON(out, result)
				}
				return writeAfterQuestions(out, ask, setupText(result, scr.color))
			})
			if err != nil {
				return err
			}
			if ask != nil {
				if result, err = runSetupMenu(cmd.Context(), ready, setupMenu{ask: ask, machine: ready.Machine, repos: repos, seeds: seeds}, result); err != nil {
					return err
				}
			}
			return setupOutcome(result.Checks, ask != nil)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "Report what is open and change nothing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

// setupOutcome is how a run of setup ends: done, work for the caller, or a menu left with checks still open.
func setupOutcome(checks []ng.Check, asked bool) error {
	open := len(ng.OpenChecks(checks))
	switch {
	case open == 0:
		return nil
	// Without a terminal nothing could be asked, so what is open is work for the caller, as with --check.
	case !asked:
		return errCheckFoundWork
	}
	return fmt.Errorf("setup is not finished: %d of %d checks still open", open, len(checks))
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
	if sameChecks(first.Checks, again.Checks) {
		return again, nil
	}
	if err := menu.ask.paragraph(setupText(again, menu.ask.color)); err != nil {
		return setup.Result{}, fmt.Errorf("print setup: %w", err)
	}
	return again, nil
}

// sameChecks leaves out Wrote and Updated, which say what the first run did and which a second look never repeats.
func sameChecks(a, b []ng.Check) bool {
	return slices.EqualFunc(a, b, func(x, y ng.Check) bool {
		return x.Name == y.Name && x.Group == y.Group && x.State == y.State && slices.Equal(x.LoggedIn, y.LoggedIn) &&
			x.Default == y.Default && x.Diagnostic == y.Diagnostic
	})
}

// setupText is the checklist, then every item that is not ok, warnings included, so the user sees each fix.
func setupText(result setup.Result, color bool) string {
	var text strings.Builder
	writeChecklist(&text, result.Checks, color)
	for _, check := range ng.NotOK(result.Checks) {
		text.WriteString("\n")
		writeDiagnostic(&text, check.Diagnostic)
	}
	if len(ng.OpenChecks(result.Checks)) == 0 {
		text.WriteString("\nReady.\n")
	}
	return text.String()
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
			fmt.Fprintf(text, "%s%s %-*s   %s\n", indent, checkMark(false, color), width, check.Name, check.State)
		case check.Wrote != "":
			fmt.Fprintf(text, "%s%s %-*s   wrote %s\n", indent, checkMark(true, color), width, check.Name, check.Wrote)
		case check.Updated != "":
			fmt.Fprintf(text, "%s%s %-*s   updated %s\n", indent, checkMark(true, color), width, check.Name, check.Updated)
		case check.Removed != "":
			fmt.Fprintf(text, "%s%s %-*s   removed %s, which ng no longer ships\n", indent, checkMark(true, color), width, check.Name, check.Removed)
		case len(check.LoggedIn) > 0:
			fmt.Fprintf(text, "%s%s %-*s   logged in to %s\n", indent, checkMark(true, color), width, check.Name, strings.Join(check.LoggedIn, ", "))
		case check.Default != "":
			fmt.Fprintf(text, "%s%s %-*s   %s\n", indent, checkMark(true, color), width, check.Name, unsupportedID(check.Default))
		default:
			text.WriteString(indent + checkMark(true, color) + " " + check.Name + "\n")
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
	Updated    string         `json:"updated,omitempty"`
	Removed    string         `json:"removed,omitempty"`
	Default    string         `json:"default,omitempty"`
	Diagnostic *ng.Diagnostic `json:"diagnostic,omitempty"`
}

func writeSetupJSON(out io.Writer, result setup.Result) error {
	view := setupJSON{
		Ready:   len(ng.OpenChecks(result.Checks)) == 0,
		Applied: orEmpty(result.Applied),
		Checks:  make([]checkJSON, 0, len(result.Checks)),
	}
	for _, check := range result.Checks {
		item := checkJSON{
			Name: check.Name, Group: check.Group, State: check.State,
			LoggedIn: check.LoggedIn, Wrote: check.Wrote, Updated: check.Updated, Removed: check.Removed, Default: check.Default,
		}
		if check.State != ng.CheckOK {
			item.Diagnostic = &check.Diagnostic
		}
		view.Checks = append(view.Checks, item)
	}
	return writeJSON(out, view)
}
