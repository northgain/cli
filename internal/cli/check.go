package cli

import (
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/checkout"
	"github.com/northgain/cli/internal/ng"
)

// errChecksFailed ends a check that found a problem; the checklist already said what and where.
var errChecksFailed = errors.New("a check failed")

const checksPass = "All checks pass."

// Checkouts is what ng check is given: its use case, and the folder cmd/ng found it runs in.
type Checkouts struct {
	Check checkout.Check
	Dir   string
	// Problem is why ng could not tell which folder it runs in. ng check fails with it and reads nothing.
	Problem error
}

func newCheckCommand(c Checkouts, scr screen) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check the repos below this folder for settings that clash",
		Long: "Check the repos below this folder for settings that clash.\n\n" +
			"Check reads every .ng folder in this folder and below it, and reports each service whose copies differ\n" +
			"and each ticket prefix two tracker files define, naming where they are.\n" +
			"It follows no link, and leaves out hidden folders other than .ng and dependency folders such as node_modules.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if c.Problem != nil {
				return commandError(cmd, c.Problem)
			}
			result, err := c.Check.Run(cmd.Context(), checkout.CheckInput{Root: c.Dir})
			err = respond(cmd, err, false, func(out io.Writer) error {
				if asJSON {
					return writeCheckJSON(out, result)
				}
				return writeText(out, checklistText(result.Checks, scr.color, checksPass))
			})
			if err == nil && len(ng.OpenChecks(result.Checks)) > 0 {
				return commandError(cmd, errChecksFailed)
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

type checkResultJSON struct {
	Pass   bool        `json:"pass"`
	Checks []checkJSON `json:"checks"`
}

func writeCheckJSON(out io.Writer, result checkout.CheckResult) error {
	return writeJSON(out, checkResultJSON{Pass: len(ng.OpenChecks(result.Checks)) == 0, Checks: newChecksJSON(result.Checks)})
}
