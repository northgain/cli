package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// lookAtMessages is how often the hub's store is looked at, which costs one read of a counter while nothing changes.
const lookAtMessages = 250 * time.Millisecond

// newHubWatchCommand prints the agents with unread messages, one line of JSON at once and on each change, for the ng run on the Mac that runs it in the hub's container.
func newHubWatchCommand(open OpenHubStore) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "watch",
		Short:  "Print the agents that have messages they have not read, as JSON, until the input ends",
		Args:   noArgs,
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		ctx, stop := context.WithCancel(cmd.Context())
		defer stop()
		// Docker leaves a command running in the container when its client dies, and only ends its input.
		// This read can end only with the input, and the process ends once the watch does, so nothing waits for it.
		go func() {
			_, _ = io.Copy(io.Discard, cmd.InOrStdin()) //nolint:errcheck // a failed read is an end of the input too
			stop()
		}()
		out := json.NewEncoder(cmd.OutOrStdout())
		err := open(ctx, *store, func(messages HubStore) error {
			return messages.WatchPending(ctx, lookAtMessages, func(pending []ng.PendingMessages) error {
				if err := out.Encode(orEmpty(pending)); err != nil {
					return fmt.Errorf("print the agents: %w", err)
				}
				return nil
			})
		})
		if ctx.Err() != nil {
			return nil //nolint:nilerr // it was told to end
		}
		return err
	}
	return cmd
}
