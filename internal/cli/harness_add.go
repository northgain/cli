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

func newHarnessAddCommand(add setup.Add, color bool, terminal *os.File) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "add <harness>",
		Short: "Add a harness, then offer to log in to it",
		Long: "Add a harness ng supports to config.toml, then offer to log in to one of its providers.\n\n" +
			"The login can be skipped, and the harness stays added whatever the login does.\n" +
			"With no terminal, or with --json, it only adds.",
		Args: atMostArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.AddInput{}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			if terminal != nil && !asJSON {
				in.Ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
			}
			result, err := add.Run(cmd.Context(), in)
			var name setup.NameError
			switch {
			case errors.As(err, &name):
				return usageError{command: cmd.CommandPath(), err: name}
			case err != nil && result.HarnessID == "":
				return fmt.Errorf("harness add: %w", err)
			}
			write := writeAddJSON
			if !asJSON {
				write = writeAddText
			}
			if printErr := write(cmd.OutOrStdout(), result); printErr != nil {
				return fmt.Errorf("print harness add: %w", errors.Join(printErr, err))
			}
			if err != nil {
				return fmt.Errorf("harness add: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}

func writeAddText(out io.Writer, result setup.AddResult) error {
	var text strings.Builder
	if !result.Offered {
		text.WriteString(addedLine(result))
	}
	switch {
	case result.Provider != "":
		text.WriteString(savedLogin(result.Harness, result.Provider))
	case result.LoginChecked && !result.LoggedIn:
		fmt.Fprintf(&text, "Not logged in yet: run ng harness login %s\n", result.HarnessID)
	}
	if text.Len() == 0 {
		return nil
	}
	printed := text.String()
	// The offer already said the harness was added, so what follows it starts after a blank line.
	if result.Offered {
		printed = "\n" + printed
	}
	_, err := io.WriteString(out, printed)
	return err //nolint:wrapcheck // the caller says what was being printed
}

func addedLine(result setup.AddResult) string {
	if result.Added {
		return fmt.Sprintf("Added %s.\n", result.Harness)
	}
	return fmt.Sprintf("%s is already added.\n", result.Harness)
}

type addJSON struct {
	Harness string `json:"harness"`
	Added   bool   `json:"added"`
	// LoggedIn is left out when the Keychain did not answer, rather than claim there is no login.
	LoggedIn *bool `json:"logged_in,omitempty"`
}

func writeAddJSON(out io.Writer, result setup.AddResult) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	view := addJSON{Harness: result.HarnessID, Added: result.Added}
	if result.LoginChecked {
		view.LoggedIn = &result.LoggedIn
	}
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
