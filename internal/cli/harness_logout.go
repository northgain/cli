package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessLogoutCommand(logout setup.Logout, color bool, terminal *os.File) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "logout <harness> [provider]",
		Short: "Remove a harness's login from the Keychain",
		Long: "Remove one provider's login of an added harness from the Keychain. The harness stays added.\n\n" +
			"With no provider named, it asks for one when the harness has more than one, and with --yes it removes every one.",
		Args: atMostArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.LogoutInput{Yes: yes}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			if len(args) > 1 {
				in.Provider = args[1]
			}
			ask := askerFor(cmd, terminal, color, asJSON)
			if ask != nil {
				in.Ask = logoutAsker{ask}
			}
			result, err := logout.Run(cmd.Context(), in)
			if err != nil && len(result.Removed) == 0 {
				return commandError(cmd, err, asJSON)
			}
			return printThenReturn(cmd, err, asJSON, func(out io.Writer) error {
				if asJSON {
					return writeLogoutJSON(out, result)
				}
				return writeRemovalText(out, logoutLines(result.Harness, result.Removed, result.Gone), result.Declined, ask != nil && ask.wrote)
			})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

const nothingRemoved = "Nothing removed.\n"

// writeRemovalText starts after a blank line when a question was asked, so the answer stands apart from what follows.
func writeRemovalText(out io.Writer, lines string, declined, asked bool) error {
	var text strings.Builder
	if asked {
		text.WriteString("\n")
	}
	if declined {
		text.WriteString(nothingRemoved)
	}
	text.WriteString(lines)
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

func logoutLines(harness string, removed, gone []string) string {
	var text strings.Builder
	for _, provider := range removed {
		fmt.Fprintf(&text, "Removed the %s %s login from the Keychain.\n", harness, provider)
	}
	for _, provider := range gone {
		fmt.Fprintf(&text, "The %s %s login was already gone.\n", harness, provider)
	}
	return text.String()
}

type logoutJSON struct {
	Harness     string   `json:"harness"`
	Removed     []string `json:"removed"`
	AlreadyGone []string `json:"already_gone"`
}

func writeLogoutJSON(out io.Writer, result setup.LogoutResult) error {
	return writeJSON(out, newLogoutJSON(result.HarnessID, result.Removed, result.Gone))
}

// newLogoutJSON gives empty lists rather than nil, so a program reads [] and never null.
func newLogoutJSON(harness string, removed, gone []string) logoutJSON {
	return logoutJSON{Harness: harness, Removed: append([]string{}, removed...), AlreadyGone: append([]string{}, gone...)}
}
