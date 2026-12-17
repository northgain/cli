package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

func newHarnessAddCommand(add setup.Add, s screen) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "add <harness>",
		Short: "Add a harness, then offer to log in to it",
		Long: "Add a harness ng supports to config.toml, then offer to log in to one of its providers.\n\n" +
			"A harness added while there is no default harness becomes the default.\n" +
			"The login can be skipped, and the harness stays added whatever the login does.\n" +
			"With no terminal, or with --json, it only adds.",
		Args: atMostArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.AddInput{}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			if ask := askerFor(cmd, s, asJSON); ask != nil {
				in.Ask = ask
			}
			result, err := add.Run(cmd.Context(), in)
			return respond(cmd, err, result.HarnessID != "", func(out io.Writer) error {
				if asJSON {
					return writeAddJSON(out, result)
				}
				return writeAddText(out, result)
			})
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
	if result.MadeDefault {
		text.WriteString(madeDefaultLine(result.Harness))
	}
	switch {
	case result.Provider != "":
		text.WriteString(savedLogin(result.Harness, result.Provider))
	case result.Login == ng.CredentialMissing:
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
	return writeText(out, printed)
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
	// MadeDefault means the harness became the default because there was none.
	MadeDefault bool `json:"made_default"`
	// LoggedIn is left out when the Keychain did not answer, rather than claim there is no login.
	LoggedIn *bool `json:"logged_in,omitempty"`
}

func writeAddJSON(out io.Writer, result setup.AddResult) error {
	view := addJSON{Harness: result.HarnessID, Added: result.Added, MadeDefault: result.MadeDefault}
	if result.Login != ng.CredentialUnknown {
		loggedIn := result.Login == ng.CredentialStored
		view.LoggedIn = &loggedIn
	}
	return writeJSON(out, view)
}
