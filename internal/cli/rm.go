package cli

import (
	"io"
	"strings"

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
			if err == nil && result.Failed() {
				err = errNotChanged
			}
			return respond(cmd, err, len(result.Diagnostics) > 0 || err == nil, func(out io.Writer) error {
				if asJSON {
					return writeEndJSON(out, result.Agent, result.Found, result.Actions, result.Diagnostics)
				}
				return writeRemovalText(out, removeAgentLines(result), result.Declined, ask != nil && ask.wrote)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func removeAgentLines(result agent.RemoveResult) string {
	var text strings.Builder
	for _, d := range result.Diagnostics {
		writeDiagnostic(&text, d)
	}
	named := result.Agent.Named()
	switch {
	case result.Failed(), result.Declined:
	case !result.Found:
		text.WriteString("No agent is named " + named + ", so there is nothing to remove.\n")
	default:
		text.WriteString("Removed " + named + ".\n")
	}
	return text.String()
}
