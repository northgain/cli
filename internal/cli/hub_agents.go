package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// HubAgents is what ng changes of the agents the hub's store knows, from inside the hub's container.
type HubAgents interface {
	Agents(ctx context.Context) ([]ng.HubAgent, error)
	PutAgent(ctx context.Context, agent ng.HubAgent) error
	RemoveAgent(ctx context.Context, agent ng.HubAgent) error
}

// OpenHubStore opens the hub's store in the file at path while use runs, then closes it.
type OpenHubStore func(ctx context.Context, path string, use func(HubAgents) error) error

// newHubAgentsCommand lists the agents the hub knows, as JSON, for the ng on the Mac that runs it in the hub's container.
func newHubAgentsCommand(open OpenHubStore) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "agents",
		Short:  "List the agents the hub's store knows, as JSON",
		Args:   noArgs,
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		var listed []ng.HubAgent
		err := open(cmd.Context(), *store, func(members HubAgents) error {
			var err error
			listed, err = members.Agents(cmd.Context())
			return err //nolint:wrapcheck // the store says what it was doing
		})
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), orEmpty(listed))
	}
	return cmd
}
