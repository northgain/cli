package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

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
			"LOGGED IN is yes, no, malformed or unknown, as ng setup --check judges the login.\n" +
			"A harness this ng does not support is listed as unsupported.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := list.Run(cmd.Context(), setup.ListInput{})
			if err != nil {
				return fmt.Errorf("harness ls: %w", err)
			}
			write := writeLsJSON
			if !asJSON {
				write = writeLsText
			}
			if err := write(cmd.OutOrStdout(), result); err != nil {
				return fmt.Errorf("print harness ls: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the list as JSON")
	return cmd
}

func writeLsText(out io.Writer, result setup.ListResult) error {
	if len(result.Harnesses) == 0 {
		_, err := io.WriteString(out, "No harness added yet: run ng harness add <harness>\n")
		return err //nolint:wrapcheck // the caller says what was being printed
	}
	var rows strings.Builder
	rows.WriteString("HARNESS\tPROVIDER\tLOGGED IN\n")
	for _, harness := range result.Harnesses {
		if !harness.Supported() {
			fmt.Fprintf(&rows, "%s\t-\tunsupported\n", unsupportedID(harness))
			continue
		}
		for _, login := range harness.Logins {
			fmt.Fprintf(&rows, "%s\t%s\t%s\n", harness.ID, login.Provider, loginState(login.Credential))
		}
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := io.WriteString(table, rows.String()); err != nil {
		return err //nolint:wrapcheck // the caller says what was being printed
	}
	return table.Flush() //nolint:wrapcheck // the caller says what was being printed
}

// unsupportedID is the ID config.toml holds, quoted unless it is a plain ID, because a tab or line end in it would fake a row.
func unsupportedID(harness ng.HarnessFound) string {
	if !ng.IsHarnessID(harness.ID) {
		return strconv.Quote(harness.ID)
	}
	return harness.ID
}

// loginState is the LOGGED IN column of ng harness ls; the setup menu words the first two states in full.
func loginState(credential ng.CredentialState) string {
	switch credential {
	case ng.CredentialStored:
		return "yes"
	case ng.CredentialMissing:
		return "no"
	default:
		return string(credential)
	}
}

type lsJSON struct {
	Harnesses []lsHarnessJSON `json:"harnesses"`
}

type lsHarnessJSON struct {
	Harness   string        `json:"harness"`
	Supported bool          `json:"supported"`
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
		one := lsHarnessJSON{Harness: harness.ID, Supported: harness.Supported(), Logins: []lsLoginJSON{}}
		for _, login := range harness.Logins {
			one.Logins = append(one.Logins, lsLoginJSON{Provider: login.Provider, State: loginState(login.Credential), Reason: login.Problem})
		}
		view.Harnesses = append(view.Harnesses, one)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(view) //nolint:wrapcheck // the caller says what was being printed
}
