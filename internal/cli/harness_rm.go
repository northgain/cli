package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

func newHarnessRmCommand(remove setup.Remove, color bool, terminal *os.File) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "rm <harness>",
		Short: "Log out of a harness and take it out of config.toml",
		Long: "Remove an added harness: log out of every provider it has a login to, then take it out of harnesses in config.toml.\n\n" +
			"It asks first, unless --yes is given. A name in config.toml that this ng does not support can be removed too.",
		Args: atMostArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.RemoveInput{Yes: yes}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			var ask *terminalAsker
			// JSON is for a program, which cannot answer a question.
			if terminal != nil && !asJSON {
				ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
				in.Ask = ask
			}
			result, err := remove.Run(cmd.Context(), in)
			if err != nil && result.HarnessID == "" {
				return commandError(cmd, err, asJSON)
			}
			return printThenReturn(cmd, err, asJSON, func(out io.Writer) error {
				if asJSON {
					return writeRmJSON(out, result)
				}
				return writeRmText(out, result, ask != nil && ask.wrote)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func writeRmText(out io.Writer, result setup.RemoveResult, asked bool) error {
	var text strings.Builder
	if asked {
		text.WriteString("\n")
	}
	if result.Declined {
		text.WriteString(nothingRemoved)
	}
	text.WriteString(removeLines(result))
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

func removeLines(result setup.RemoveResult) string {
	lines := logoutLines(result.Harness, result.Removed, result.Gone)
	if result.TakenOut {
		lines += fmt.Sprintf("Removed %s.\n", removedName(result.HarnessID, result.Harness))
	}
	return lines
}

// removedName is the harness's name, or for a name ng does not support the ID config.toml held.
func removedName(id, name string) string {
	if name == "" {
		return unsupportedID(ng.HarnessFound{ID: id})
	}
	return name
}

type rmJSON struct {
	Harness           string   `json:"harness"`
	Removed           []string `json:"removed"`
	AlreadyGone       []string `json:"already_gone"`
	RemovedFromConfig bool     `json:"removed_from_config"`
}

func writeRmJSON(out io.Writer, result setup.RemoveResult) error {
	return writeJSON(out, rmJSON{
		Harness:           result.HarnessID,
		Removed:           append([]string{}, result.Removed...),
		AlreadyGone:       append([]string{}, result.Gone...),
		RemovedFromConfig: result.TakenOut,
	})
}
