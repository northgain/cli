package cli

import (
	"fmt"
	"io"
	"iter"
	"strconv"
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
			"LOGIN is logged in, not logged in, malformed or unknown, as ng setup --check judges the login.\n" +
			"A * before a harness marks the default.\n" +
			"A harness this ng does not support is listed as unsupported.",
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

func writeLsText(out io.Writer, result setup.ListResult) error {
	if len(result.Harnesses) == 0 {
		return writeText(out, "No harness added yet: run ng harness add <harness>\n")
	}
	var rows strings.Builder
	rows.WriteString(" \tHARNESS\tPROVIDER\tLOGIN\n")
	for harness, login := range loginRows(result.Harnesses) {
		if !harness.Supported() {
			fmt.Fprintf(&rows, "%s\t%s\t-\tunsupported\n", defaultMark(harness), unsupportedID(harness.ID))
			continue
		}
		fmt.Fprintf(&rows, "%s\t%s\t%s\t%s\n", defaultMark(harness), harness.ID, login.Provider, loginWords(login.Credential))
	}
	return writeTable(out, rows.String())
}

// loginRows yields each provider's login of each harness, and once with no login a harness this ng does not support, whose providers it does not know.
func loginRows(harnesses []ng.HarnessFound) iter.Seq2[ng.HarnessFound, ng.LoginFound] {
	return func(yield func(ng.HarnessFound, ng.LoginFound) bool) {
		for _, harness := range harnesses {
			if !harness.Supported() {
				if !yield(harness, ng.LoginFound{}) {
					return
				}
				continue
			}
			for _, login := range harness.Logins {
				if !yield(harness, login) {
					return
				}
			}
		}
	}
}

// defaultMark is a * for the default harness, and a space for any other, so a column of marks is always one character wide.
func defaultMark(harness ng.HarnessFound) string {
	if harness.Default {
		return "*"
	}
	return " "
}

// markDefault puts the default harness's mark after its name, for a list with no column for it.
func markDefault(name string, harness ng.HarnessFound) string {
	if harness.Default {
		return name + " " + defaultMark(harness)
	}
	return name
}

// unsupportedID is the ID config.toml holds, quoted unless it is a plain ID, because a tab or line end in it would fake a row.
func unsupportedID(id string) string {
	if !ng.IsHarnessID(id) {
		return strconv.Quote(id)
	}
	return id
}

// loginWords is how a login stands, in the words every list of logins uses.
func loginWords(credential ng.CredentialState) string {
	switch credential {
	case ng.CredentialStored:
		return "logged in"
	case ng.CredentialMissing:
		return "not logged in"
	default:
		return string(credential)
	}
}

// credentialJSON names how a login stands for a program, by ng's own names for it.
func credentialJSON(credential ng.CredentialState) string {
	if credential == ng.CredentialMissing {
		return "missing"
	}
	return string(credential)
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
			one.Logins = append(one.Logins, lsLoginJSON{Provider: login.Provider, State: credentialJSON(login.Credential), Reason: login.Problem})
		}
		view.Harnesses = append(view.Harnesses, one)
	}
	return writeJSON(out, view)
}
