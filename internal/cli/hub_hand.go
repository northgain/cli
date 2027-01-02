package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// HubTeams is whose each worker is in the hub's store, which only the user's ng on the Mac changes.
type HubTeams interface {
	Workers(ctx context.Context) ([]ng.HubWorker, error)
	HandWorker(ctx context.Context, over ng.Handover, at time.Time) (bool, error)
}

// newHubHandCommand moves a worker from the orchestrator --from names to the one --to does, for the ng on the Mac that runs it in the hub's container.
// It names each agent's token by its hash, so one made again since is not taken for it.
func newHubHandCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "hand <worker>",
		Short:  "Move a worker to another orchestrator, or to none, in the hub's store",
		Args:   exactArgs("a worker", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	hash := cmd.Flags().String("token-hash", "", "the hash of the worker's token, in hex")
	from := cmd.Flags().String("from", "", "the orchestrator the worker has, when it has one")
	to := cmd.Flags().String("to", "", "the orchestrator to give it to, and none to take it back")
	toHash := cmd.Flags().String("to-token-hash", "", "the hash of that orchestrator's token, in hex")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		worker, err := hubAgentOf(cmd, args[0], *hash)
		if err != nil {
			return err
		}
		worker.Role = ng.RoleWorker
		if *from != "" && !ng.IsAgentTarget(*from) {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q is not an agent's name", *from)}
		}
		over := ng.Handover{Worker: worker, From: *from}
		if *to != "" {
			if over.To, err = hubAgentOf(cmd, *to, *toHash); err != nil {
				return err
			}
			over.To.Role = ng.RoleOrchestrator
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		return open(cmd.Context(), *store, func(teams HubStore) error {
			moved, err := teams.HandWorker(cmd.Context(), over, now())
			if err != nil {
				return err //nolint:wrapcheck // the store says what it was doing
			}
			return writeJSON(cmd.OutOrStdout(), ng.HandAnswer{Moved: moved})
		})
	}
	return cmd
}
