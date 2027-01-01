package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// linkedJSON says whether the worker is its orchestrator's, since a refusal is an answer and not a failure.
type linkedJSON struct {
	Linked bool `json:"linked"`
}

// newHubRequestLinkCommand makes the worker a request made known to the hub, as the worker of the orchestrator that asked.
func newHubRequestLinkCommand(open OpenHubStore) *cobra.Command {
	var hash string
	cmd := requestStep(open, "link", "Give a request's worker to the orchestrator that asked for it", func(cmd *cobra.Command, requests HubStore, key string) error {
		token, ok := ng.ParseTokenHash(hash)
		if !ok {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --token-hash, 64 lowercase hex digits", cmd.CommandPath())}
		}
		linked, err := requests.LinkWorker(cmd.Context(), key, token)
		if err != nil {
			return err //nolint:wrapcheck // the store says what it was doing
		}
		return writeJSON(cmd.OutOrStdout(), linkedJSON{Linked: linked})
	})
	cmd.Flags().StringVar(&hash, "token-hash", "", "the hash of the worker's token, in hex")
	return cmd
}
