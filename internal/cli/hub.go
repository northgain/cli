package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
)

// Hub is what the hub commands work on: this ng's hub, and how to serve and ping one.
type Hub struct {
	Status agent.HubStatus
	Stop   agent.HubStop
	Logs   agent.HubLogs
	// Serve serves the hub, over the store at the path it is given.
	Serve ServeHub
	// Ping asks the hub at an address whether it answers.
	Ping PingHub
}

func newHubCommand(h Hub, scr screen) *cobra.Command {
	return newGroupCommand("hub", "Run the hub agents reach one another through",
		newHubServeCommand(h.Serve), newHubStatusCommand(h.Status, scr), newHubLogsCommand(h.Logs), newHubStopCommand(h.Stop), newHubPingCommand(h.Ping))
}
