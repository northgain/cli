package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

func newLsCommand(list agent.List) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List every agent and how its container is doing",
		Long: "List every agent with its kind, harness, model, ticket and state, by kind and then oldest first.\n\n" +
			"STATE is running, stopped, or failed for a container that ended with an error, such as a boot that refused.\n" +
			"A state Docker names otherwise, such as paused, is shown in Docker's word.\n" +
			"MODEL is - for an agent that uses its harness's own default, and TICKET is - for an agent started on a name.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := list.Run(cmd.Context(), agent.ListInput{})
			return respond(cmd, err, false, func(out io.Writer) error {
				if asJSON {
					return writeAgentsJSON(out, result)
				}
				return writeAgentsText(out, result)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the list as JSON")
	return cmd
}

type listedJSON struct {
	agentJSON
	State ng.AgentState `json:"state"`
}

func writeAgentsJSON(out io.Writer, result agent.ListResult) error {
	rows := make([]listedJSON, 0, len(result.Agents))
	for _, listed := range result.Agents {
		rows = append(rows, listedJSON{agentJSON: newAgentJSON(listed.Agent), State: listed.State})
	}
	return writeJSON(out, rows)
}

func writeAgentsText(out io.Writer, result agent.ListResult) error {
	if len(result.Agents) == 0 {
		return writeText(out, "No agents. Start one with: ng start worker <name>\n")
	}
	var rows strings.Builder
	rows.WriteString("NAME\tKIND\tHARNESS\tMODEL\tTICKET\tSTATE\n")
	for _, listed := range result.Agents {
		ticket := "-"
		if on, ok := listed.Ticket(); ok {
			ticket = on.String()
		}
		fmt.Fprintf(&rows, "%s\t%s\t%s\t%s\t%s\t%s\n", listed.Target, listed.Kind, listed.Harness, cmp.Or(listed.Model, "-"), ticket, listed.State)
	}
	return writeTable(out, rows.String())
}
