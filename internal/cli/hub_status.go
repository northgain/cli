package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

var errHubDown = errors.New("the hub does not answer")

func newHubStatusCommand(status agent.HubStatus, scr screen) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Say whether the hub runs, answers, and is this ng's version",
		Long: "Say whether this ng's hub runs, answers, and is the version this ng wants, with the fix when it is not.\n\n" +
			"Every release of ng shares one hub, ng-hub, whose store outlives an update.\n" +
			"A build of ng that is no release has a hub and store of its own, named by its hash.\n" +
			"Other builds' hubs are listed with the commands that remove them, as ng never removes them itself.\n" +
			"It exits 1 when Docker or the hub does not answer.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := status.Run(cmd.Context(), agent.HubStatusInput{})
			return respondDiagnosed(cmd, err, false, result.Diagnostics, errHubDown, func(out io.Writer) error {
				if asJSON {
					report := result.Report
					report.Others = orEmpty(report.Others)
					return writeJSON(out, report)
				}
				return writeHubStatus(out, result.Report, scr.color)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print how the hub stands as JSON")
	return cmd
}

func writeHubStatus(out io.Writer, report ng.HubReport, color bool) error {
	var text strings.Builder
	text.WriteString(checkMark(report.Problem == nil, color) + " " + report.Words() + "\n")
	if report.Problem != nil {
		if report.Problem.Detail != "" {
			text.WriteString("  " + report.Problem.Detail + "\n")
		}
		if report.Problem.Fix != "" {
			text.WriteString("  Fix: " + report.Problem.Fix + "\n")
		}
	}
	text.WriteString("  Store: the volume " + report.Volume + "\n")
	if len(report.Others) > 0 {
		text.WriteString("\nOther builds' hubs, which ng never removes:\n")
		for _, other := range report.Others {
			text.WriteString("  " + other.Container + " (" + string(other.State) + ", ng " + other.Version + ")\n")
			for _, command := range other.RemoveCommands {
				text.WriteString("    " + command + "\n")
			}
		}
	}
	return writeText(out, text.String())
}
