package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubRequestDecideCommand keeps the user's answer to a request that waits for it, and prints whether it still did. The answer has no default, so neither is given by mistake.
func newHubRequestDecideCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	var yes bool
	cmd := requestStep(open, "decide", "Keep the user's yes or no to a request", func(cmd *cobra.Command, requests HubStore, key string) error {
		if !cmd.Flags().Changed("yes") {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --yes=true or --yes=false", cmd.CommandPath())}
		}
		decided, err := requests.DecideRequest(cmd.Context(), key, yes, now())
		if err != nil {
			return err //nolint:wrapcheck // the store says what it was doing
		}
		return writeJSON(cmd.OutOrStdout(), ng.DecideAnswer{Decided: decided})
	})
	cmd.Flags().BoolVar(&yes, "yes", false, "whether the user says yes")
	return cmd
}
