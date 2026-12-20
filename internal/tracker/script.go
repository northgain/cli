// Package tracker runs a tracker's script, the program on this Mac that talks to the tracker.
package tracker

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

type runner interface {
	RunWithOptions(ctx context.Context, opts command.Options, name string, args ...string) (command.Result, error)
}

// Scripts are the trackers' scripts on this Mac, each in its tracker's folder.
type Scripts struct {
	runner runner
	dir    string
}

// New returns the scripts in the tracker folders under dir, run through r. An empty dir means the home directory is not known.
func New(r runner, dir string) Scripts {
	return Scripts{runner: r, dir: dir}
}

// Get asks the tracker whose settings file is file about ticket.
func (s Scripts) Get(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) (ng.TicketDetails, error) {
	result, err := s.run(ctx, file, "get", ticket)
	if err != nil {
		return ng.TicketDetails{}, err
	}
	details, err := ng.ParseTicketReply([]byte(result.Stdout))
	if err != nil {
		return ng.TicketDetails{}, fmt.Errorf("%s get %s printed %w", file.Tracker, ticket, err)
	}
	return details, nil
}

// Start tells the tracker whose settings file is file that work on ticket has started.
func (s Scripts) Start(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) error {
	_, err := s.run(ctx, file, "start", ticket)
	return err
}

// run hands the script the settings file as it is written, on its standard input, so ng never reads more of it than the prefix.
func (s Scripts) run(ctx context.Context, file ng.TrackerFile, verb string, ticket ng.Ticket) (command.Result, error) {
	switch {
	case s.dir == "":
		return command.Result{}, fmt.Errorf("%s %s: the home directory is not known, so ng cannot find the tracker", verb, ticket)
	case !ng.IsTrackerName(file.Tracker):
		return command.Result{}, fmt.Errorf("%s %s: %q cannot name a tracker", verb, ticket, file.Tracker)
	}
	if parsed, ok := ng.ParseTicket(ticket.String()); !ok || parsed != ticket {
		return command.Result{}, fmt.Errorf("%s: %q is not a ticket", verb, ticket)
	}
	script := filepath.Join(s.dir, file.Tracker, ng.TrackerScript)
	result, err := s.runner.RunWithOptions(ctx, command.Options{Input: string(file.Settings)}, script, verb, ticket.String())
	if err != nil {
		return result, fmt.Errorf("%s %s %s: %w", file.Tracker, verb, ticket, result.Explain(err))
	}
	return result, nil
}
