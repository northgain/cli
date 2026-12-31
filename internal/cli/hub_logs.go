package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
)

var errNoHubLog = errors.New("the hub has no log")

func newHubLogsCommand(logs agent.HubLogs) *cobra.Command {
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Print what the hub logged",
		Long:  "Print what this ng's hub logged. With -f, go on printing each new line until Ctrl-C.",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			var written error
			result, err := logs.Run(cmd.Context(), agent.HubLogsInput{Follow: follow, Output: func(line string) {
				if written == nil {
					written = writeText(out, line+"\n")
				}
			}})
			if written != nil {
				return fmt.Errorf("print the hub's log: %w", errors.Join(written, err))
			}
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errNoHubLog, func(out io.Writer) error {
				var text strings.Builder
				writeDiagnostics(&text, result.Diagnostics)
				return writeText(out, text.String())
			})
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Go on printing each new line until Ctrl-C")
	return cmd
}
