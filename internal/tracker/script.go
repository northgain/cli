// Package tracker runs a tracker's script, the program on this Mac that talks to the tracker.
package tracker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
	// configDir is ng's config directory, which holds the trackers folder.
	configDir string
}

// New returns the scripts in the trackers folder of configDir, run through r. An empty configDir means the home directory is not known.
func New(r runner, configDir string) Scripts {
	return Scripts{runner: r, configDir: configDir}
}

// Get asks the tracker whose settings file is file about ticket.
func (s Scripts) Get(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) (ng.TicketDetails, error) {
	result, err := s.run(ctx, file, "get", ticket)
	if err != nil {
		return ng.TicketDetails{}, err
	}
	details, err := ng.ParseTicketReply([]byte(result.Stdout))
	if err != nil {
		return ng.TicketDetails{}, fmt.Errorf("%s get %s: the reply %w", file.Tracker, ticket, err)
	}
	return details, nil
}

// Children asks the tracker whose settings file is file for every ticket under ticket, at any depth.
func (s Scripts) Children(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) ([]ng.TicketChild, error) {
	result, err := s.run(ctx, file, "children", ticket)
	if err != nil {
		return nil, err
	}
	children, err := ng.ParseChildrenReply(ticket, []byte(result.Stdout))
	if err != nil {
		return nil, fmt.Errorf("%s children %s: the reply %w", file.Tracker, ticket, err)
	}
	return children, nil
}

// Start tells the tracker whose settings file is file that work on ticket has started.
func (s Scripts) Start(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) error {
	_, err := s.run(ctx, file, "start", ticket)
	return err
}

// run hands the script its settings file unread, so ng never reads more of it than the prefix.
func (s Scripts) run(ctx context.Context, file ng.TrackerFile, verb string, ticket ng.Ticket) (command.Result, error) {
	switch {
	case s.configDir == "":
		return command.Result{}, fmt.Errorf("%s %s: the home directory is not known, so ng cannot find the tracker", verb, ticket)
	case !ng.IsTrackerName(file.Tracker):
		return command.Result{}, fmt.Errorf("%s %s: %q cannot name a tracker", verb, ticket, file.Tracker)
	}
	if parsed, ok := ng.ParseTicket(ticket.String()); !ok || parsed != ticket {
		return command.Result{}, fmt.Errorf("%s: %q is not a ticket", verb, ticket)
	}
	script := filepath.Join(s.configDir, ng.TrackersDir, file.Tracker, ng.TrackerScript)
	result, err := s.runner.RunWithOptions(ctx, command.Options{Input: string(file.Settings)}, script, verb, ticket.String())
	if errors.Is(err, fs.ErrNotExist) && missing(script) {
		return result, fmt.Errorf("%s %s %s: %w: no script at %s", file.Tracker, verb, ticket, ng.ErrTrackerNotInstalled, script)
	}
	if err != nil {
		return result, fmt.Errorf("%s %s %s: %w", file.Tracker, verb, ticket, result.Explain(err))
	}
	return result, nil
}

// missing is whether nothing is at path, so a script that names an interpreter that is missing is not taken for no script.
func missing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}
