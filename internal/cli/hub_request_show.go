package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubRequestShowCommand records that the user is asked about a request, and what they read, from its input. One shown before keeps what it has, so it can be run again.
func newHubRequestShowCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	return requestStep(open, "show", "Have a request wait for the user, who reads what the input holds", func(cmd *cobra.Command, requests HubStore, key string) error {
		shown, err := readHubText(cmd)
		if err != nil {
			return fmt.Errorf("read what the user is shown: %w", err)
		}
		if err := ng.CheckApprovalDetails(shown); err != nil {
			return err //nolint:wrapcheck // it says what it read
		}
		return requests.ShowRequest(cmd.Context(), key, shown, now())
	})
}
