package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

func newHandCommand(hand agent.Hand, s screen) *cobra.Command {
	var back, yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "hand <worker> [orchestrator]",
		Short: "Hand a worker to an orchestrator, or take it back",
		Long: "Hand a worker to an orchestrator, which can then message, read and control it, or take it back with --back.\n" +
			"The worker keeps running, with its conversation. It and the orchestrator are each told.\n\n" +
			"It asks before it takes a worker from another orchestrator, unless --yes is given.",
		Args: func(cmd *cobra.Command, args []string) error {
			misuse := func(what string) error {
				return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q takes %s", cmd.CommandPath(), what)}
			}
			switch {
			case len(args) > 2:
				return atMostArgs(2)(cmd, args)
			case back && len(args) == 2:
				return misuse("an orchestrator or --back, not both")
			case len(args) == 0, !back && len(args) == 1, slices.Contains(args, ""):
				return misuse("a worker, and an orchestrator or --back")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, asJSON)
			result, err := hand.Run(cmd.Context(), agent.HandInput{Worker: args[0], To: arg(args, 1), Yes: yes, Ask: ask.orNone()})
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotChanged, func(out io.Writer) error {
				if asJSON {
					return writeHandJSON(out, result)
				}
				return writeAfterQuestions(out, ask, handLines(result))
			})
		},
	}
	cmd.Flags().BoolVar(&back, "back", false, "Take the worker back from its orchestrator")
	cmd.Flags().BoolVar(&yes, "yes", false, "Take the worker from another orchestrator without asking")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func handLines(result agent.HandResult) string {
	var text strings.Builder
	writeDiagnostics(&text, result.Diagnostics)
	if !result.Failed() {
		text.WriteString(result.Said() + "\n")
	}
	return text.String()
}

type handJSON struct {
	agentJSON
	// Orchestrator has the worker now, and From had it when the run began. Each is empty for none, and null when the run was refused, since ng may not know.
	Orchestrator *string         `json:"orchestrator"`
	From         *string         `json:"from"`
	Actions      []ng.HandAction `json:"actions"`
	Diagnostics  []ng.Diagnostic `json:"diagnostics"`
}

func writeHandJSON(out io.Writer, result agent.HandResult) error {
	said := handJSON{agentJSON: newAgentJSON(result.Agent), Actions: orEmpty(result.Actions), Diagnostics: orEmpty(result.Diagnostics)}
	if !result.Failed() {
		owner := result.Handover.Owner(result.Actions)
		said.Orchestrator, said.From = &owner, &result.Handover.From
	}
	return writeJSON(out, said)
}
