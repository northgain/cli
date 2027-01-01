package cli

import (
	"time"

	"github.com/spf13/cobra"
)

// newHubRequestTakeCommand marks a request taken and prints it as JSON.
func newHubRequestTakeCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	return requestStep(open, "take", "Take an orchestrator's request, and print it as JSON", func(cmd *cobra.Command, requests HubRequests, key string) error {
		request, found, err := requests.TakeRequest(cmd.Context(), key, now())
		if err == nil && !found {
			err = errNotTaken
		}
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), request)
	})
}
