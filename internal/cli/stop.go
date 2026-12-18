package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// errNotChanged ends a stop or a removal that was refused; the reason was already printed with its fix.
var errNotChanged = errors.New("the agent was not changed")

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
			if err == nil && result.Failed() {
				err = errNotChanged
			}
			return respond(cmd, err, len(result.Diagnostics) > 0 || err == nil, func(out io.Writer) error {
				if asJSON {
					return writeEndJSON(out, result.Agent, result.Found, result.Actions, result.Diagnostics)
				}
				return writeStopText(out, result)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func writeStopText(out io.Writer, result agent.StopResult) error {
	var text strings.Builder
	for _, d := range result.Diagnostics {
		writeDiagnostic(&text, d)
	}
	named := result.Agent.Named()
	switch {
	case result.Failed():
	case !result.Found:
		text.WriteString("No agent is named " + named + ", so there is nothing to stop.\n")
	case len(result.Actions) == 0:
		text.WriteString(named + " is already stopped.\n")
	default:
		text.WriteString("Stopped " + named + ".\n")
		if result.Agent.Kind != "" {
			text.WriteString("Start it again with: " + result.Agent.StartCommand() + "\n")
		}
	}
	return writeText(out, text.String())
}

// endJSON is what ng stop and ng rm found, and what they did.
type endJSON struct {
	ng.Agent
	Container string `json:"container"`
	// Found means the agent had a container when the run began.
	Found       bool            `json:"found"`
	Actions     []ng.EndAction  `json:"actions"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeEndJSON(out io.Writer, found ng.Agent, there bool, actions []ng.EndAction, diagnostics []ng.Diagnostic) error {
	view := endJSON{
		Agent: found, Found: there,
		Actions: append([]ng.EndAction{}, actions...), Diagnostics: append([]ng.Diagnostic{}, diagnostics...),
	}
	if found.Target != "" {
		view.Container = found.Container()
	}
	return writeJSON(out, view)
}
