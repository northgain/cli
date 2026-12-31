package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// defaultHubAddress is where the hub listens when --listen is not given.
const defaultHubAddress = ":7878"

// ServeHub serves the hub until ctx is done, then lets the calls in progress finish.
// It calls serving with the address it listens on, once it does.
type ServeHub func(ctx context.Context, in HubServe, serving func(address string)) error

// HubServe is where the hub listens, and the file of its store.
type HubServe struct {
	Listen string
	Store  string
}

func newHubServeCommand(serve ServeHub) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the hub's tools to agents over HTTP until stopped",
		Args:  noArgs,
	}
	listen := cmd.Flags().String("listen", defaultHubAddress, "the address to listen on")
	store := cmd.Flags().String("store", "", "the file of the hub's store, made when it is missing")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *store == "" {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --store", cmd.CommandPath())}
		}
		out := cmd.OutOrStdout()
		var written error
		err := serve(cmd.Context(), HubServe{Listen: *listen, Store: *store}, func(address string) {
			if err := writeText(out, "Serving the hub on "+address+". Stop it with Ctrl-C.\n"); err != nil {
				written = fmt.Errorf("say where the hub listens: %w", err)
			}
		})
		if err != nil {
			return err
		}
		if err := writeText(out, "Stopped the hub.\n"); err != nil {
			return errors.Join(written, fmt.Errorf("say the hub stopped: %w", err))
		}
		return written
	}
	return cmd
}
