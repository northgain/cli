package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// errNotChanged ends a stop, a removal or a handover that was refused; the reason was already printed with its fix.
var errNotChanged = errors.New("the agent was not changed")

// respondEnd ends ng stop and ng rm: it prints what the run found and did, as JSON or as text.
func respondEnd(cmd *cobra.Command, result agent.EndResult, err error, asJSON bool, text func(out io.Writer) error) error {
	return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotChanged, func(out io.Writer) error {
		if asJSON {
			return writeEndJSON(out, result)
		}
		return text(out)
	})
}

// endLines says what a stop or a removal did. ending is the action that stops or removes.
func endLines(result agent.EndResult, ending ng.EndAction) string {
	var text strings.Builder
	writeDiagnostics(&text, result.Diagnostics)
	if !result.Failed() && !result.Declined {
		text.WriteString(result.Agent.Ended(ending, result.Found, result.Actions) + "\n")
	}
	return text.String()
}

type endJSON struct {
	agentJSON
	// Found means the agent had a container when the run began.
	Found       bool            `json:"found"`
	Actions     []ng.EndAction  `json:"actions"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeEndJSON(out io.Writer, result agent.EndResult) error {
	return writeJSON(out, endJSON{
		agentJSON: newAgentJSON(result.Agent), Found: result.Found,
		Actions: orEmpty(result.Actions), Diagnostics: orEmpty(result.Diagnostics),
	})
}
