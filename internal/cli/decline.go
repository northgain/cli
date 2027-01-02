package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
)

func newDeclineCommand(decide agent.Decide, s screen) *cobra.Command {
	return decideCommand(&cobra.Command{
		Use:   "decline [id]",
		Short: "Say no to what an orchestrator asked you for",
		Long: "Say no to an orchestrator that asked to start, stop, restart or remove a worker. Nothing is done, and it is told so.\n" +
			"ng ls lists each request that waits for you, with its ID. With no ID it is the only one that waits.",
	}, decide, s, &agent.DecideInput{})
}
