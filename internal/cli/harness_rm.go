package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessRmCommand(remove setup.Remove, s screen) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "rm <harness>",
		Short: "Log out of a harness and take it out of config.toml",
		Long: "Remove an added harness: log out of every provider it has a login to, then take it out of harnesses in config.toml.\n" +
			"Removing the default harness leaves no default, and never picks another.\n\n" +
			"It asks first, unless --yes is given. A name in config.toml that this ng does not support can be removed too.",
		Args: atMostArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.RemoveInput{Yes: yes}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			ask := askerFor(cmd, s, asJSON)
			if ask != nil {
				in.Ask = ask
			}
			result, err := remove.Run(cmd.Context(), in)
			return respond(cmd, err, result.HarnessID != "", func(out io.Writer) error {
				if asJSON {
					return writeRmJSON(out, result)
				}
				return writeRemovalText(out, removeLines(result), result.Declined, ask != nil && ask.wrote)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func removeLines(result setup.RemoveResult) string {
	lines := logoutLines(result.Harness, result.Removed, result.Gone)
	name := removedName(result.HarnessID, result.Harness)
	if result.TakenOut {
		lines += fmt.Sprintf("Removed %s.\n", name)
	}
	if result.NoDefault {
		lines += fmt.Sprintf("%s was the default harness, and now there is none: run ng harness default <harness>\n", name)
	}
	return lines
}

// removedName is the harness's name, or for a name ng does not support the ID config.toml held.
func removedName(id, name string) string {
	if name == "" {
		return unsupportedID(id)
	}
	return name
}

type rmJSON struct {
	logoutJSON
	RemovedFromConfig bool `json:"removed_from_config"`
	// NoDefault means the harness was the default, so there is none now.
	NoDefault bool `json:"no_default"`
}

func writeRmJSON(out io.Writer, result setup.RemoveResult) error {
	return writeJSON(out, rmJSON{logoutJSON: newLogoutJSON(result.HarnessID, result.Removed, result.Gone), RemovedFromConfig: result.TakenOut, NoDefault: result.NoDefault})
}
