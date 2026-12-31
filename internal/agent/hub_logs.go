package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// HubLogReader finds the hub's container, and reads what it logged.
type HubLogReader interface {
	FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error)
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

// HubLogsResult says why there is no log, and is empty when the log was passed on.
type HubLogsResult struct {
	Diagnostics []ng.Diagnostic
}

// Run passes on the hub's log, and with Follow each new line until ctx ends. A line is shown without what would act on the terminal.
func (l HubLogs) Run(ctx context.Context, in HubLogsInput) (HubLogsResult, error) {
	found, err := l.Logs.FindHub(ctx, l.Hub)
	if err != nil {
		return HubLogsResult{}, fmt.Errorf("look at the hub: %w", err)
	}
	if found.State == ng.ContainerMissing {
		return HubLogsResult{Diagnostics: listed(l.Hub.Report(found).Problem)}, nil
	}
	output := func(line string) { in.Output(ng.Printable(line)) }
	return HubLogsResult{}, l.Logs.HubLogs(ctx, l.Hub.Container, in.Follow, output) //nolint:wrapcheck // the adapter names the hub
}
