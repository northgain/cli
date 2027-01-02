package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// newHubRequestBeginCommand records that a taken request is being carried out, and prints how it stands as JSON.
func newHubRequestBeginCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	var ran string
	var running bool
	cmd := requestStep(open, "begin", "Record that a request is being carried out, and print how it stands as JSON", func(cmd *cobra.Command, requests HubRequests, key string) error {
		lastRun, err := ng.ParseRun(ran)
		if err != nil {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("--last-run is not a time: %q", ran)}
		}
		standing, found, err := requests.BeginRequest(cmd.Context(), key, ng.WorkerRun{Started: lastRun, Running: running}, now())
		if err != nil {
			return err //nolint:wrapcheck // the store says what it was doing
		}
		if !found {
			standing = ng.RequestStanding{Closed: true}
		}
		return writeJSON(cmd.OutOrStdout(), standing)
	})
	cmd.Flags().StringVar(&ran, "last-run", "", "when the worker's container last started, as Docker gives it, left out for one that never did")
	cmd.Flags().BoolVar(&running, "running", false, "the worker's container runs")
	return cmd
}
