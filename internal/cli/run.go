package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// RunRunner wakes agents that have messages until ctx is done. It calls running once it is the one runner of this ng's hub.
type RunRunner func(ctx context.Context, running func()) error

func newRunCommand(run RunRunner) *cobra.Command {
	return &cobra.Command{
		Use:   "run",
		Short: "Wake agents that have a message, until stopped",
		Long: "Wake each agent that another agent sent a message through the hub, by typing one fixed line into its session,\n" +
			"and start, stop and restart workers as their orchestrators ask. Only one ng run runs at a time.\n\n" +
			"An agent is woken while it is working, waiting or done, never while it is blocked, and a stopped one once it runs again.\n" +
			"An agent whose prompt holds text you have not sent is not woken until you send or clear it, and ng ls says so.\n\n" +
			"ng setup installs a LaunchAgent that keeps ng run going, so you need not run it yourself.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			var written error
			err := run(cmd.Context(), func() {
				if err := writeText(out, "Waking agents that have a message. Stop it with Ctrl-C.\n"); err != nil {
					written = fmt.Errorf("say that it runs: %w", err)
				}
			})
			// Stopping it is how it ends, so a stop is no failure.
			if err != nil && (cmd.Context().Err() == nil || !errors.Is(err, context.Canceled)) {
				return err
			}
			return written
		},
	}
}
