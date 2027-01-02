package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubWokenCommand records that an agent was woken for its messages, for the ng run on the Mac that runs it in the hub's container.
func newHubWokenCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "woken <agent>",
		Short:  "Record in the hub's store that an agent was woken for its messages",
		Args:   exactArgs("an agent", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	through := cmd.Flags().Int64("through", 0, "the ID of the newest message it was woken for")
	chased := cmd.Flags().Int64("chased", 0, "the ID of the newest message it was woken for once more")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !ng.IsAgentTarget(args[0]) {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q is not an agent's name", args[0])}
		}
		if *through < 0 || *chased < 0 || *through+*chased == 0 {
			return usageError{command: cmd.CommandPath(), err: errors.New("--through or --chased needs the ID of a message")}
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		return open(cmd.Context(), *store, func(messages HubStore) error {
			return messages.MarkWoken(cmd.Context(), args[0], ng.WakeFor{Newest: *through, Chased: *chased}, now())
		})
	}
	return cmd
}
