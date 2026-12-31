package service

import (
	"context"
)

// Stop stops a service's container and keeps it and its volumes, so its data outlasts the stop.
type Stop struct {
	Checkout Checkout
	Services Services
}

// StopInput is the service to stop, and the folder whose repo it is of when Repo is empty.
type StopInput struct {
	Dir  string
	Name string
	// Repo names the service's repo, such as northgain/monorepo.
	Repo string
	// Yes stops without asking, though running agents use the service.
	Yes bool
	// Ask is who confirms. With none and no Yes, a stop that running agents would feel changes nothing.
	Ask Asker
}

// Run stops a service that runs, asking first when running agents use it. A stopped or missing one is left as it is,
// and a Repo that has none is refused, listing the repos running it, since it may be mistyped.
func (s Stop) Run(ctx context.Context, in StopInput) (Result, error) {
	return s.Services.run(ctx, s.Checkout, run{Kind: stopping, Dir: in.Dir, Name: in.Name, Repo: in.Repo, Yes: in.Yes, Ask: in.Ask})
}
