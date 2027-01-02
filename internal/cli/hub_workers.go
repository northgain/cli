package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubWorkersCommand lists whose each worker is, as JSON, for the ng on the Mac that runs it in the hub's container.
func newHubWorkersCommand(open OpenHubStore) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "workers",
		Short:  "List each worker that has an orchestrator in the hub's store, as JSON",
		Args:   noArgs,
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		var owned []ng.HubWorker
		err := open(cmd.Context(), *store, func(teams HubStore) error {
			var err error
			owned, err = teams.Workers(cmd.Context())
			return err //nolint:wrapcheck // the store says what it was doing
		})
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), orEmpty(owned))
	}
	return cmd
}
