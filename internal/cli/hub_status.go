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
			"Other builds' hubs, and the LaunchAgents that keep their ng run going, are listed with the commands that remove them, as ng never removes them itself.\n" +
			"It exits 1 when Docker does not answer, or when the hub runs and does not answer, or is in a state ng does not change. A hub the next agent's start brings up exits 0.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := status.Run(cmd.Context(), agent.HubStatusInput{})
			return respondDiagnosed(cmd, err, false, hubProblems(result.Report), errHubDown, func(out io.Writer) error {
				if asJSON {
					report := result.Report
					report.Others, report.LaunchAgents = orEmpty(report.Others), orEmpty(report.LaunchAgents)
					return writeJSON(out, report)
				}
				return writeHubStatus(out, result.Report, scr.color)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print how the hub stands as JSON")
	return cmd
}

// hubProblems is the report's problem as a run's diagnostics, which fail the command only when it is an error.
func hubProblems(report ng.HubReport) []ng.Diagnostic {
	if report.Problem == nil {
		return nil
	}
	return []ng.Diagnostic{*report.Problem}
}

func writeRemovable(text *strings.Builder, name, state string, commands []string) {
	text.WriteString("  " + name + " (" + state + ")\n")
	for _, command := range commands {
		text.WriteString("    " + command + "\n")
	}
}

func writeHubStatus(out io.Writer, report ng.HubReport, color bool) error {
	var text strings.Builder
	text.WriteString(checkMark(report.Problem == nil, color) + " ")
	if report.Problem != nil {
		writeDiagnostic(&text, *report.Problem)
	} else {
		text.WriteString(report.Words() + "\n")
	}
	text.WriteString("  Store: the volume " + report.Volume + "\n")
	if len(report.Others) > 0 {
		text.WriteString("\nOther builds' hubs, which ng never removes:\n")
		for _, other := range report.Others {
			state := string(other.State)
			if other.State == ng.ContainerMissing {
				state = "gone, but its network is left"
			}
			if other.Version != "" {
				state += ", ng " + other.Version
			}
			writeRemovable(&text, other.Container, state, other.RemoveCommands)
		}
	}
	if len(report.LaunchAgents) > 0 {
		text.WriteString("\nOther builds' LaunchAgents, which ng never removes:\n")
		for _, other := range report.LaunchAgents {
			state := "not loaded"
			if other.Loaded {
				state = "loaded"
			}
			if other.Program != "" {
				state += ", runs " + other.Program
			}
			writeRemovable(&text, other.Label, state, other.RemoveCommands)
		}
	}
	if report.LaunchAgentsProblem != nil {
		text.WriteString("\n")
		writeDiagnostic(&text, *report.LaunchAgentsProblem)
	}
	return writeText(out, text.String())
}
