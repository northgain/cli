package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

func newHarnessLsCommand(list setup.List) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List each added harness and provider, and whether it is logged in",
		Long: "List each harness in config.toml and each of its providers, and whether a login to it is stored.\n\n" +
			"LOGIN is one of: " + loginStates() + ", as ng setup --check judges the login.\n" +
			"A * before a harness marks the default.\n" +
			"A harness this ng does not support is listed as " + notSupported + ".",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := list.Run(cmd.Context(), setup.ListInput{})
			return respond(cmd, err, false, func(out io.Writer) error {
				if asJSON {
					return writeLsJSON(out, result)
				}
				return writeLsText(out, result)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the list as JSON")
	return cmd
}

// loginStates is every way a login can stand, in the words the LOGIN column shows them in.
func loginStates() string {
	var words []string
	for _, state := range ng.CredentialStates() {
		words = append(words, state.Words())
	}
	return strings.Join(words, ", ")
}

func writeLsText(out io.Writer, result setup.ListResult) error {
	if len(result.Harnesses) == 0 {
		return writeText(out, "No harness added yet: run ng harness add <harness>\n")
	}
	var rows strings.Builder
	rows.WriteString(" \tHARNESS\tPROVIDER\tLOGIN\n")
	for _, row := range loginRows(result.Harnesses) {
		if row.Login == nil {
			fmt.Fprintf(&rows, "%s\t%s\t-\t%s\n", defaultMark(row.Harness), unsupportedID(row.Harness.ID), notSupported)
			continue
		}
		fmt.Fprintf(&rows, "%s\t%s\t%s\t%s\n", defaultMark(row.Harness), row.Harness.ID, row.Login.Provider, row.Login.Credential.Words())
	}
	return writeTable(out, rows.String())
}

type lsJSON struct {
	Harnesses []lsHarnessJSON `json:"harnesses"`
}

type lsHarnessJSON struct {
	Harness   string        `json:"harness"`
	Supported bool          `json:"supported"`
	Default   bool          `json:"default"`
	Logins    []lsLoginJSON `json:"logins"`
}

type lsLoginJSON struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
}

func writeLsJSON(out io.Writer, result setup.ListResult) error {
	view := lsJSON{Harnesses: []lsHarnessJSON{}}
	for _, harness := range result.Harnesses {
		one := lsHarnessJSON{Harness: harness.ID, Supported: harness.Supported(), Default: harness.Default, Logins: []lsLoginJSON{}}
		for _, login := range harness.Logins {
			one.Logins = append(one.Logins, lsLoginJSON{Provider: login.Provider, State: login.Credential.Words(), Reason: login.Problem})
		}
		view.Harnesses = append(view.Harnesses, one)
	}
	return writeJSON(out, view)
}
