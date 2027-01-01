package cli

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
)

func newHubStopCommand(stop agent.HubStop) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the hub, keeping its store",
		Long: "Stop this ng's hub. A release's hub keeps its container and store, and the next agent's start starts it again.\n" +
			"A build of ng that is no release removes its own hub, with its store and image, and the LaunchAgent that keeps its ng run going.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := stop.Run(cmd.Context(), agent.HubStopInput{})
			return respond(cmd, err, len(result.Actions) > 0, func(out io.Writer) error {
				return writeText(out, result.Hub.Stopped(result.Actions)+"\n")
			})
		},
	}
}
