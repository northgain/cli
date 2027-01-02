package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubRequestWaitingCommand lists the requests that wait for the user, as JSON, for the ng on the Mac that runs it in the hub's container.
func newHubRequestWaitingCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "waiting",
		Short:  "List the requests that wait for the user's yes, as JSON",
		Args:   noArgs,
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		var waiting []ng.Approval
		err := open(cmd.Context(), *store, func(requests HubStore) error {
			var err error
			waiting, err = requests.Approvals(cmd.Context(), now())
			return err //nolint:wrapcheck // the store says what it was doing
		})
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), orEmpty(waiting))
	}
	return cmd
}
