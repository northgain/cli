package cli

import (
	"encoding/json"
	"errors"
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
			var ask *terminalAsker
			// JSON is for a program, which cannot answer a question.
			if terminal != nil && !asJSON {
				ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
				in.Ask = logoutAsker{ask}
			}
			result, err := logout.Run(cmd.Context(), in)
			var name setup.NameError
			command := strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")
			switch {
			case errors.As(err, &name):
				return usageError{command: cmd.CommandPath(), err: name}
			case errors.Is(err, setup.ErrNoOneToAsk) && asJSON:
				return needsYesError{command: command + " --json"}
			case errors.Is(err, setup.ErrNoOneToAsk):
				return needsTerminalError{command: command, or: "pass --yes"}
			case err != nil && len(result.Removed) == 0:
				return fmt.Errorf("harness logout: %w", err)
			}
			write := writeLogoutJSON
			if !asJSON {
				asked := ask != nil && ask.wrote
				write = func(out io.Writer, result setup.LogoutResult) error { return writeLogoutText(out, result, asked) }
			}
			if printErr := write(cmd.OutOrStdout(), result); printErr != nil {
				return fmt.Errorf("print harness logout: %w", errors.Join(printErr, err))
			}
			if err != nil {
				return fmt.Errorf("harness logout: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Remove without asking for confirmation")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func writeLogoutText(out io.Writer, result setup.LogoutResult, asked bool) error {
	var text strings.Builder
	if asked {
		text.WriteString("\n")
	}
	if result.Declined {
		text.WriteString("Nothing removed.\n")
	}
	text.WriteString(logoutLines(result))
	_, err := io.WriteString(out, text.String())
	return err //nolint:wrapcheck // the caller says what was being printed
}

// logoutLines is one line for each login removed and each already gone.
func logoutLines(result setup.LogoutResult) string {
	var text strings.Builder
	for _, provider := range result.Removed {
		fmt.Fprintf(&text, "Removed the %s %s login from the Keychain.\n", result.Harness, provider)
	}
	for _, provider := range result.Gone {
		fmt.Fprintf(&text, "The %s %s login was already gone.\n", result.Harness, provider)
	}
	return text.String()
}

type logoutJSON struct {
	Harness     string   `json:"harness"`
	Removed     []string `json:"removed"`
	AlreadyGone []string `json:"already_gone"`
}

func writeLogoutJSON(out io.Writer, result setup.LogoutResult) error {
	view := logoutJSON{
		Harness:     result.HarnessID,
		Removed:     append([]string{}, result.Removed...),
		AlreadyGone: append([]string{}, result.Gone...),
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
