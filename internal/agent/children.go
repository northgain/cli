package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Children reads what is under an orchestrator's own ticket from the ticket's tracker, as it is now, and changes nothing there.
type Children struct {
	Containers Containers
	Settings   Settings
	Tickets    Tickets
	Requests   Requests
	Hub        ng.Hub
}

// ChildrenInput is the orchestrator's request. Its ticket is not in it: ng knows that from the orchestrator's container.
type ChildrenInput struct {
	For ng.HubRequest
}

// ChildrenResult is the tickets under the orchestrator's own.
type ChildrenResult struct {
	// Found is nil when Diagnostics say why they could not be read.
	Found       *ng.TicketChildren
	Diagnostics []ng.Diagnostic
}

// Run finds the orchestrator's ticket and the tracker it is on, as a start does, then asks that tracker for the ticket's children.
func (c Children) Run(ctx context.Context, in ChildrenInput) (ChildrenResult, error) {
	standing, err := begin(ctx, c.Requests, c.Hub, in.For, ng.WorkerRun{})
	if err != nil {
		return ChildrenResult{}, err
	}
	if refused := standing.Refused(in.For, ng.Agent{}, false); refused != nil {
		return ChildrenResult{Diagnostics: listed(refused)}, nil
	}
	lead, _, _, err := findAgent(ctx, c.Containers, in.For.Orchestrator)
	if err != nil {
		return ChildrenResult{}, err
	}
	ticket, refused := in.For.OwnTicket(lead)
	if refused != nil {
		return ChildrenResult{Diagnostics: listed(refused)}, nil
	}
	settings, _, err := readSettings(ctx, c.Settings, nil)
	if err != nil {
		return ChildrenResult{}, err
	}
	lookup, problems, err := c.Tickets.find(ctx, ticket.String(), settings.File.Repos, ng.ReadTicketTracker)
	if err != nil || ng.Stopped(problems) {
		return ChildrenResult{Diagnostics: problems}, err
	}
	on, refused := lookup.Prefixes.TicketOf(ticket.String())
	if on == nil && refused == nil {
		gone := ng.NoTracker(ticket)
		refused = &gone
	}
	if refused != nil {
		return ChildrenResult{Diagnostics: append(problems, *refused)}, nil
	}
	children, err := c.Tickets.Trackers.Children(ctx, on.Tracker, ticket)
	refused, err = failedWith(ctx, err, ng.OwnChildrenUnread(*on, lookup.Seed))
	if problems = append(problems, listed(refused)...); err != nil || refused != nil {
		return ChildrenResult{Diagnostics: problems}, err
	}
	return ChildrenResult{Found: ng.ChildrenOf(ticket, children), Diagnostics: problems}, nil
}
