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

// lookAtWork is how often the hub's store is looked at, which costs one read of a counter while nothing changes.
const lookAtWork = 250 * time.Millisecond

// newHubWatchCommand prints the agents with unread messages, the messages neither closed nor reported, the open requests and whose each worker is, one line of JSON at once and on each change, for the ng on the Mac that runs it in the hub's container.
func newHubWatchCommand(open OpenHubStore) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "watch",
		Short:  "Print the agents that have messages they have not read, the messages not closed or reported, the requests not yet answered, and whose each worker is, as JSON, until the input ends",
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
		err := open(ctx, *store, func(hub HubStore) error {
			return hub.WatchWork(ctx, lookAtWork, func(work ng.HubWork) error {
				if err := out.Encode(ng.HubWork{Pending: orEmpty(work.Pending), Unclosed: orEmpty(work.Unclosed), Requests: orEmpty(work.Requests), Workers: orEmpty(work.Workers), Approvals: orEmpty(work.Approvals)}); err != nil {
					return fmt.Errorf("print the work: %w", err)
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
