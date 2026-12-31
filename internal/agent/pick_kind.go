package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// PickKind picks the kind of a new agent on a ticket from the ticket's children, as a start that names no kind does, and starts nothing.
// It takes no agent's lock, so the start it previews is never refused for it.
type PickKind struct {
	Settings Settings
	Tickets  Tickets
}

// PickKindInput is the ticket a new agent would be started on.
type PickKindInput struct {
	Target string
}

// PickKindResult is the kind picked, and why, or the diagnostics that say why none could be.
type PickKindResult struct {
	Pick        *ng.KindPick
	Diagnostics []ng.Diagnostic
}

// Run looks the ticket's tracker up, then asks it for the ticket's children.
func (p PickKind) Run(ctx context.Context, in PickKindInput) (PickKindResult, error) {
	settings, err := p.Settings.Agents(ctx)
	if err != nil {
		return PickKindResult{}, fmt.Errorf("read config: %w", err)
	}
	lookup, problems, err := p.Tickets.find(ctx, in.Target, settings.File.Repos, ng.ReadTicketTracker)
	if err != nil || ng.Stopped(problems) {
		return PickKindResult{Diagnostics: problems}, err
	}
	on, refused := lookup.Prefixes.TicketOf(in.Target)
	if on == nil && refused == nil {
		name := ng.NeedsKind(in.Target)
		refused = &name
	}
	if refused != nil {
		return PickKindResult{Diagnostics: append(problems, *refused)}, nil
	}
	children, refused, err := p.Tickets.children(ctx, lookup, in.Target)
	if problems = append(problems, listed(refused)...); err != nil || refused != nil {
		return PickKindResult{Diagnostics: problems}, err
	}
	pick := ng.PickKind(on.Ticket, children)
	return PickKindResult{Pick: &pick, Diagnostics: problems}, nil
}
