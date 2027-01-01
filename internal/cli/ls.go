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
		Short: "List every agent and what it is doing",
		Long: "List every agent with its kind, harness, model, ticket and state, by kind and then oldest first.\n\n" +
			"STATE is what a running agent's harness says it is doing: working, waiting when it has not worked yet or its error was cleared, done when it finished,\n" +
			"or blocked, with the question or the error that needs you on the line below.\n" +
			"It is running for an agent whose harness has not said, as one made by an older ng never does, stopped,\n" +
			"or failed for a container that ended with an error, such as a boot that refused.\n" +
			"A state Docker names otherwise, such as paused, is shown in Docker's word.\n" +
			"MODEL is - for an agent that uses its harness's own default, and TICKET is - for an agent started on a name.\n\n" +
			"Below the list is each agent with a message it was not woken for, and whether the hub or ng run is down, each with its fix.",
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

// listJSON is the whole list. Hub and Run say whether a message wakes an agent, and Diagnostics what keeps it from doing so.
type listJSON struct {
	Agents      []listedJSON    `json:"agents"`
	Hub         ng.HubState     `json:"hub"`
	Run         ng.RunnerState  `json:"run"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

type listedJSON struct {
	agentJSON
	ng.Activity
	Diagnostic *ng.Diagnostic `json:"diagnostic,omitempty"`
	// Held is why the agent was not woken for a message it has.
	Held *ng.Diagnostic `json:"held,omitempty"`
}

func writeAgentsJSON(out io.Writer, result agent.ListResult) error {
	rows := make([]listedJSON, 0, len(result.Agents))
	for _, listed := range result.Agents {
		row := listedJSON{agentJSON: newAgentJSON(listed.Agent), Activity: listed.Activity, Diagnostic: listed.Unread}
		if held, ok := result.Waking.Held[listed.Target]; ok {
			row.Held = &held
		}
		rows = append(rows, row)
	}
	return writeJSON(out, listJSON{Agents: rows, Hub: result.Waking.Hub, Run: result.Waking.Runner, Diagnostics: orEmpty(result.Waking.Problems)})
}

func writeAgentsText(out io.Writer, result agent.ListResult) error {
	if len(result.Agents) == 0 {
		return writeText(out, "No agents. Start one with: "+ng.Agent{Kind: ng.WorkerKind, Target: "<name>"}.StartCommand()+"\n")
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
	lines, err := tableLines(rows.String())
	if err != nil {
		return err
	}
	var text strings.Builder
	text.WriteString(lines[0])
	for i, listed := range result.Agents {
		text.WriteString(lines[i+1])
		if listed.Message != "" {
			text.WriteString("  " + listed.Message + "\n")
		}
	}
	for _, listed := range result.Agents {
		if listed.Unread != nil {
			writeDiagnostic(&text, *listed.Unread)
		}
		if held, ok := result.Waking.Held[listed.Target]; ok {
			writeDiagnostic(&text, held)
		}
	}
	writeDiagnostics(&text, result.Waking.Problems)
	return writeText(out, text.String())
}
