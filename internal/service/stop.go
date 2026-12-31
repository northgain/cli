package service

import (
	"context"
)

// Stop stops a service's container and keeps it and its volumes, so its data outlasts the stop.
type Stop struct {
	Services Services
}

// StopInput is the service to stop.
type StopInput struct {
	Name string
	// Yes stops without asking, though running agents use the service.
	Yes bool
	// Ask is who confirms. With none and no Yes, a stop that running agents would feel changes nothing.
	Ask Asker
}

// Run stops a service that runs, asking first when running agents use it. A stopped or missing one is left as it is.
func (s Stop) Run(ctx context.Context, in StopInput) (Result, error) {
	return s.Services.run(ctx, Checkout{}, run{Kind: stopping, Name: in.Name, Yes: in.Yes, Ask: in.Ask})
}
