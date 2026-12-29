package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// errNotUpdated ends an update that stopped on a problem; the problem was already printed with why.
var errNotUpdated = errors.New("ng was not updated")

func newUpdateCommand(update setup.Update, version string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the newest release of ng",
		Long: "Install the newest release of ng over the one that runs.\n\n" +
			"ng asks GitHub for the newest release, checks its download against the release's checksum and that it runs,\n" +
			"then moves it over this program in one step. Any problem leaves ng as it was.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := update.Run(cmd.Context(), setup.UpdateInput{Version: version})
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errNotUpdated, func(out io.Writer) error {
				if asJSON {
					return writeUpdateJSON(out, result)
				}
				return writeUpdateText(out, result)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func writeUpdateText(out io.Writer, result setup.UpdateResult) error {
	var text strings.Builder
	writeDiagnostics(&text, result.Diagnostics)
	switch {
	case result.Failed():
	case result.Updated:
		text.WriteString("Updated " + result.Path + " from " + result.Before + " to " + result.After + ".\n")
	default:
		text.WriteString(ng.VersionLine(result.After) + " is up to date.\n")
	}
	return writeText(out, text.String())
}

type updateJSON struct {
	Updated     bool            `json:"updated"`
	Path        string          `json:"path"`
	Before      string          `json:"before"`
	After       string          `json:"after"`
	Diagnostics []ng.Diagnostic `json:"diagnostics"`
}

func writeUpdateJSON(out io.Writer, result setup.UpdateResult) error {
	return writeJSON(out, updateJSON{
		Updated:     result.Updated,
		Path:        result.Path,
		Before:      result.Before,
		After:       result.After,
		Diagnostics: orEmpty(result.Diagnostics),
	})
}
