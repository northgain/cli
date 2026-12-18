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

// respondEnd ends ng stop and ng rm: it prints what the run found and did, as JSON or as text.
func respondEnd(cmd *cobra.Command, result agent.EndResult, err error, asJSON bool, text func(out io.Writer) error) error {
	if err == nil && result.Failed() {
		err = errNotChanged
	}
	return respond(cmd, err, len(result.Diagnostics) > 0 || err == nil, func(out io.Writer) error {
		if asJSON {
			return writeEndJSON(out, result)
		}
		return text(out)
	})
}

// endLines says what a stop or a removal did. verb is what it does, as in "stop", and done what it did, as in "stopped".
func endLines(result agent.EndResult, verb, done string) string {
	var text strings.Builder
	for _, d := range result.Diagnostics {
		writeDiagnostic(&text, d)
	}
	named := result.Agent.Named()
	switch {
	case result.Failed(), result.Declined:
	case !result.Found:
		text.WriteString("No agent is named " + named + ", so there is nothing to " + verb + ".\n")
	case len(result.Actions) == 0:
		text.WriteString(named + " is already " + done + ".\n")
	default:
		text.WriteString(strings.ToUpper(done[:1]) + done[1:] + " " + named + ".\n")
	}
	return text.String()
}

type endJSON struct {
	ng.Agent
	Container string `json:"container"`
	// Found means the agent had a container when the run began.
	Found       bool            `json:"found"`
	Actions     []ng.EndAction  `json:"actions"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeEndJSON(out io.Writer, result agent.EndResult) error {
	view := endJSON{
		Agent: result.Agent, Found: result.Found,
		Actions: append([]ng.EndAction{}, result.Actions...), Diagnostics: append([]ng.Diagnostic{}, result.Diagnostics...),
	}
	// A name ng refused finds no agent, so it has no container.
	if result.Agent.Target != "" {
		view.Container = result.Agent.Container()
	}
	return writeJSON(out, view)
}
