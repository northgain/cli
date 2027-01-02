package cli

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubReportCommand tells a message's sender and the orchestrator what the input holds, for the ng run on the Mac that runs it in the hub's container.
// One already closed or reported is left as it is, so it can be run again.
func newHubReportCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "report <message>",
		Short:  "Tell a message's sender and the orchestrator that it was not closed, with what the input holds",
		Args:   exactArgs("a message's ID", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q is not a message's ID", args[0])}
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		text, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), ng.MostHubText+1))
		if err == nil {
			err = ng.CheckHubText(string(text))
		}
		if err != nil {
			return fmt.Errorf("read the report: %w", err)
		}
		return open(cmd.Context(), *store, func(messages HubStore) error {
			return messages.ReportMessage(cmd.Context(), id, string(text), now())
		})
	}
	return cmd
}
