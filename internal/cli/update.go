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

// Program is the ng that runs: the use case that updates it, and its file, which cmd/ng found.
type Program struct {
	Update setup.Update
	// Path is the program's file, with every link followed.
	Path string
	// Problem is why ng could not find its own file. ng update fails with it and does nothing.
	Problem error
}

func newUpdateCommand(p Program, version string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the newest release of ng",
		Long: "Install the newest release of ng over the one that runs.\n\n" +
			"ng asks GitHub for the newest release, checks its download against the release's checksum and that it runs,\n" +
			"then moves it over this program in one step. Any problem leaves ng as it was.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if p.Problem != nil {
				return commandError(cmd, p.Problem)
			}
			result, err := p.Update.Run(cmd.Context(), setup.UpdateInput{Version: version, Path: p.Path})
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
		text.WriteString("ng " + result.After + " is up to date.\n")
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
