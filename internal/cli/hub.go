package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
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
	// Open opens the hub's store, for the commands ng runs in the hub's container to read and change it.
	Open OpenHubStore
}

func newHubCommand(h Hub, scr screen, now func() time.Time) *cobra.Command {
	return newGroupCommand("hub", "Run the hub agents reach one another through",
		newHubServeCommand(h.Serve), newHubStatusCommand(h.Status, scr), newHubLogsCommand(h.Logs), newHubStopCommand(h.Stop), newHubPingCommand(h.Ping),
		newHubAgentsCommand(h.Open), newHubJoinCommand(h.Open, now), newHubLeaveCommand(h.Open, now), newHubWorkersCommand(h.Open), newHubHandCommand(h.Open, now), newHubWatchCommand(h.Open), newHubWokenCommand(h.Open, now), newHubReportCommand(h.Open, now), newHubRequestCommand(h.Open, now))
}

// storeFlag is the hub's store that ng hub serve, and the commands ng runs in the hub's container, open.
func storeFlag(cmd *cobra.Command) *string {
	return cmd.Flags().String("store", "", "the file of the hub's store")
}

func requireStore(cmd *cobra.Command, store string) error {
	if store == "" {
		return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --store", cmd.CommandPath())}
	}
	return nil
}

func checkAgentName(cmd *cobra.Command, name string) error {
	if !ng.IsAgentTarget(name) {
		return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q is not an agent's name", name)}
	}
	return nil
}

// hubAgentOf is the agent and token hash a hub command was given, or the misuse that refuses them.
func hubAgentOf(cmd *cobra.Command, target, hash string) (ng.HubAgent, error) {
	if err := checkAgentName(cmd, target); err != nil {
		return ng.HubAgent{}, err
	}
	parsed, ok := ng.ParseTokenHash(hash)
	if !ok {
		return ng.HubAgent{}, usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q needs --token-hash, 64 lowercase hex digits", cmd.CommandPath())}
	}
	return ng.HubAgent{Target: target, TokenHash: parsed}, nil
}

// readHubText reads a command's input up to one byte past what the hub keeps, so that a longer text is refused and never cut.
func readHubText(cmd *cobra.Command) (string, error) {
	text, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), ng.MostHubText+1))
	return string(text), err
}
