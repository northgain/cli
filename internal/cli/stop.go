package cli

import (
	"io"
	"slices"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

func newStopCommand(stop agent.Stop) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stop <name>",
		Short: "Stop an agent and keep it",
		Long: "Stop an agent's container and keep it, so ng start resumes its harness on the conversation it had.\n\n" +
			"Stopping an agent that is stopped or missing changes nothing.",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := stop.Run(cmd.Context(), agent.StopInput{Target: args[0]})
			return respondEnd(cmd, result, err, asJSON, func(out io.Writer) error {
				text := endLines(result, ng.StopContainer)
				if slices.Contains(result.Actions, ng.StopContainer) && result.Agent.Kind != "" {
					text += "Start it again with: " + result.Agent.StartCommand() + "\n"
				}
				return writeText(out, text)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}
