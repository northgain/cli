package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubJoinCommand makes an agent known to the hub by the hash of its token, for the ng on the Mac that runs it in the hub's container.
func newHubJoinCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "join <agent>",
		Short:  "Make an agent known to the hub's store",
		Args:   exactArgs("an agent", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	role := cmd.Flags().String("role", "", "the agent's role: worker or orchestrator")
	hash := cmd.Flags().String("token-hash", "", "the hash of the agent's token, in hex")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		agent, err := hubAgentOf(cmd, args[0], *hash)
		if err != nil {
			return err
		}
		if agent.Role = ng.HubRole(*role); !agent.Role.Known() {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --role worker or --role orchestrator", cmd.CommandPath())}
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		return open(cmd.Context(), *store, func(members HubStore) error {
			return members.PutAgent(cmd.Context(), agent, now())
		})
	}
	return cmd
}
