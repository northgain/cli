package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
)

func newRmCommand(remove agent.Remove, s screen) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "rm <name>",
		Short: "Remove an agent and its container",
		Long: "Remove an agent's container, running or not.\n" +
			"Its conversation and any work it has not pushed are lost.\n\n" +
			"It asks first, unless --yes is given. Removing an agent that is missing changes nothing.",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := agent.RemoveInput{Target: args[0], Yes: yes}
			ask := askerFor(cmd, s, asJSON)
			if ask != nil {
				in.Ask = ask
			}
			result, err := remove.Run(cmd.Context(), in)
			return respondEnd(cmd, result, err, asJSON, func(out io.Writer) error {
				return writeRemovalText(out, endLines(result, "remove", "removed"), result.Declined, ask != nil && ask.wrote)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}
