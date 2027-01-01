package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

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
			"Setup looks for the programs ng needs, writes ng's default config file, and prints a checklist.\n" +
			"A kind file an older ng wrote is removed, unless it was edited, since ng now has its own built in.\n" +
			"It installs a LaunchAgent, which has macOS keep ng run going.\n" +
			"It never installs a program: for each open item it prints the command that fixes it, when it knows one.\n" +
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
				return writeAfterQuestions(out, ask, checklistText(result.Checks, scr.color, setupReady))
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
	if err := menu.ask.paragraph(checklistText(again.Checks, menu.ask.color, setupReady)); err != nil {
		return setup.Result{}, fmt.Errorf("print setup: %w", err)
	}
	return again, nil
}

// sameChecks leaves out Wrote and Removed, which say what the first run did and which a second look never repeats.
func sameChecks(a, b []ng.Check) bool {
	return slices.EqualFunc(a, b, func(x, y ng.Check) bool {
		return x.Name == y.Name && x.Group == y.Group && x.State == y.State && slices.Equal(x.LoggedIn, y.LoggedIn) &&
			x.Default == y.Default && x.Diagnostic == y.Diagnostic
	})
}

const setupReady = "Ready."

type setupJSON struct {
	Ready   bool             `json:"ready"`
	Applied []ng.SetupAction `json:"applied"`
	Checks  []checkJSON      `json:"checks"`
}

func writeSetupJSON(out io.Writer, result setup.Result) error {
	return writeJSON(out, setupJSON{
		Ready:   len(ng.OpenChecks(result.Checks)) == 0,
		Applied: orEmpty(result.Applied),
		Checks:  newChecksJSON(result.Checks),
	})
}
