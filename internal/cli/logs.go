package cli

import (
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// errNotRead ends a read that was refused; the reason was already printed with its fix.
var errNotRead = errors.New("the agent was not read")

func newLogsCommand(logs agent.Logs) *cobra.Command {
	var (
		asJSON bool
		last   int
	)
	cmd := &cobra.Command{
		Use:   "logs <name>",
		Short: "Print what an agent said and did, oldest first",
		Long: "Print the conversation an agent's harness saved, oldest first, then the end of what its screen shows now.\n\n" +
			"Each tool the agent ran is one line, followed by the first 10 lines of what it answered.\n" +
			"A stopped agent is read from a copy, and is never started. The logins and tokens ng gave the agent are shown as [redacted].",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if last < 0 {
				return usageError{command: cmd.CommandPath(), err: errors.New("--last takes a number of entries, 0 or more")}
			}
			result, err := logs.Run(cmd.Context(), agent.LogsInput{Target: args[0], Last: last})
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotRead, func(out io.Writer) error {
				if asJSON {
					return writeLogsJSON(out, result)
				}
				return writeText(out, logsText(result))
			})
		},
	}
	cmd.Flags().IntVarP(&last, "last", "n", 0, "Print only the last `N` entries of the conversation; 0 prints them all")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the log as JSON")
	return cmd
}

func logsText(result agent.LogsResult) string {
	var text strings.Builder
	if result.LeftOut > 0 {
		text.WriteString("The conversation's first " + strconv.Itoa(result.LeftOut) + " bytes were left out, past the size ng reads.\n\n")
	}
	if result.Agent.Target != "" && len(result.Entries) == 0 && !ng.Stopped(result.Diagnostics) {
		text.WriteString(result.Agent.Named() + " has saved no conversation yet.\n")
	}
	for _, entry := range result.Entries {
		switch {
		case entry.Words != nil:
			text.WriteString(string(entry.Words.Speaker) + ":\n")
			writeIndented(&text, entry.Words.Text)
		case entry.Tool != nil:
			text.WriteString(strings.TrimSpace("tool "+entry.Tool.Name+" "+entry.Tool.Input) + "\n")
			for _, line := range entry.Tool.Output {
				text.WriteString("  │ " + line + "\n")
			}
			if entry.Tool.LinesLeft > 0 {
				text.WriteString("  │ … " + strconv.Itoa(entry.Tool.LinesLeft) + " more " + plural(entry.Tool.LinesLeft, "line", "lines") + "\n")
			}
		}
	}
	if len(result.Screen) > 0 {
		text.WriteString("\nOn its screen now:\n")
		for _, line := range result.Screen {
			text.WriteString("  " + line + "\n")
		}
	}
	if len(result.Diagnostics) > 0 && text.Len() > 0 {
		text.WriteString("\n")
	}
	writeDiagnostics(&text, result.Diagnostics)
	return text.String()
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

type logsJSON struct {
	agentJSON
	LeftOut     int             `json:"left_out"`
	Entries     []logEntryJSON  `json:"entries"`
	Screen      []string        `json:"screen"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

// logEntryJSON is words, with their speaker, or a tool call.
type logEntryJSON struct {
	Speaker ng.Speaker `json:"speaker,omitempty"`
	Text    string     `json:"text,omitempty"`
	Tool    *toolJSON  `json:"tool,omitempty"`
}

type toolJSON struct {
	Name      string   `json:"name"`
	Input     string   `json:"input"`
	Output    []string `json:"output"`
	LinesLeft int      `json:"lines_left"`
}

func writeLogsJSON(out io.Writer, result agent.LogsResult) error {
	entries := make([]logEntryJSON, 0, len(result.Entries))
	for _, entry := range result.Entries {
		switch {
		case entry.Words != nil:
			entries = append(entries, logEntryJSON{Speaker: entry.Words.Speaker, Text: entry.Words.Text})
		case entry.Tool != nil:
			tool := entry.Tool
			entries = append(entries, logEntryJSON{Tool: &toolJSON{Name: tool.Name, Input: tool.Input, Output: orEmpty(tool.Output), LinesLeft: tool.LinesLeft}})
		}
	}
	return writeJSON(out, logsJSON{
		agentJSON: newAgentJSON(result.Agent), LeftOut: result.LeftOut, Entries: entries,
		Screen: orEmpty(result.Screen), Diagnostics: orEmpty(result.Diagnostics),
	})
}
