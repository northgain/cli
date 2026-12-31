package cli

import (
	"context"

	"github.com/spf13/cobra"
)

// PingHub asks the hub at address whether it answers.
type PingHub func(ctx context.Context, address string) error

// newHubPingCommand is the hub's health check, which its image runs inside its container.
func newHubPingCommand(ping PingHub) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "ping",
		Short:  "Exit 0 when the hub answers",
		Args:   noArgs,
		Hidden: true,
	}
	address := cmd.Flags().String("address", defaultHubAddress(), "the address the hub listens on")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return ping(cmd.Context(), *address)
	}
	return cmd
}
