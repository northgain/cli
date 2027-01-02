package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

func newRmCommand(remove agent.Remove, s screen) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "rm <name>",
		Short: "Remove an agent and its container",
		Long: "Remove an agent's container, running or not.\n" +
			"Its conversation and any work it has not pushed are lost.\n\n" +
			"It asks first, unless --yes is given, and lists the files not committed, the stashes and the commits not pushed in each repo it clones. Removing an agent that is missing changes nothing.",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, asJSON)
			result, err := remove.Run(cmd.Context(), agent.RemoveInput{Target: args[0], Yes: yes, Ask: ask.orNone()})
			return respondEnd(cmd, result.EndResult, err, asJSON, func(out io.Writer) error {
				return writeRemovalText(out, ask, endLines(result.EndResult, ng.RemoveContainer), result.Declined)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}
