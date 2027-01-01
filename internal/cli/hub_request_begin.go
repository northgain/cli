package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// newHubRequestBeginCommand records that a taken request is being carried out, and prints how it stands as JSON.
func newHubRequestBeginCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	var ran string
	cmd := requestStep(open, "begin", "Record that a request is being carried out, and print how it stands as JSON", func(cmd *cobra.Command, requests HubStore, key string) error {
		var lastRun time.Time
		if ran != "" {
			var err error
			if lastRun, err = time.Parse(time.RFC3339Nano, ran); err != nil {
				return usageError{command: cmd.CommandPath(), err: fmt.Errorf("--last-run is not a time: %q", ran)}
			}
		}
		standing, found, err := requests.BeginRequest(cmd.Context(), key, lastRun, now())
		if err == nil && !found {
			err = errNotTaken
		}
		if err != nil {
			return err
		}
		return writeJSON(cmd.OutOrStdout(), standing)
	})
	cmd.Flags().StringVar(&ran, "last-run", "", "when the worker's container last started, as Docker gives it, left out for one that never did")
	return cmd
}
