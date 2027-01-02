package cli

import (
	"time"

	"github.com/spf13/cobra"
)

// newHubRequestTakeCommand marks a request taken and prints it as JSON.
func newHubRequestTakeCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	var needsYes bool
	cmd := requestStep(open, "take", "Take an orchestrator's request, and print it as JSON", func(cmd *cobra.Command, requests HubStore, key string) error {
		request, found, err := requests.TakeRequest(cmd.Context(), key, needsYes, now())
		if err == nil && !found {
			err = errNotTaken
		}
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), request)
	})
	cmd.Flags().BoolVar(&needsYes, "needs-yes", false, "the user has to say yes before it is carried out")
	return cmd
}
