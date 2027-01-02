package cli

import (
	"time"

	"github.com/spf13/cobra"
)

// newHubLeaveCommand revokes an agent's token, for the ng on the Mac that runs it in the hub's container.
// It names the token's hash, so a token a start gave the agent since is kept.
func newHubLeaveCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "leave <agent>",
		Short:  "Revoke an agent's token in the hub's store",
		Args:   exactArgs("an agent", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	hash := cmd.Flags().String("token-hash", "", "the hash of the agent's token, in hex")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		agent, err := hubAgentOf(cmd, args[0], *hash)
		if err != nil {
			return err
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		return open(cmd.Context(), *store, func(members HubStore) error {
			return members.RemoveAgent(cmd.Context(), agent, now())
		})
	}
	return cmd
}
