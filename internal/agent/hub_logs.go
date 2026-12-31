package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// HubLogReader reads what the hub's container logged.
type HubLogReader interface {
	HubLogs(ctx context.Context, container string, follow bool, output func(string)) error
}

// HubLogs passes on what this ng's hub logged.
type HubLogs struct {
	Hub  ng.Hub
	Logs HubLogReader
}

// HubLogsInput says whether to go on with each new line, and where each line goes.
type HubLogsInput struct {
	Follow bool
	Output func(line string)
}

// HubLogsResult is empty: each line is passed on as it comes.
type HubLogsResult struct{}

// Run passes on the hub's log, and with Follow each new line until ctx ends.
func (l HubLogs) Run(ctx context.Context, in HubLogsInput) (HubLogsResult, error) {
	return HubLogsResult{}, l.Logs.HubLogs(ctx, l.Hub.Container, in.Follow, in.Output) //nolint:wrapcheck // the adapter names the hub
}
