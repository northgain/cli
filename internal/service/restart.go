package service

import (
	"context"
)

// Restart stops a service, then starts it from its folder in a checkout, under one lock, so no other run comes between.
type Restart struct {
	Checkout Checkout
	Services Services
}

// RestartInput is the service to restart, and the folder its copies are looked for in, and below.
type RestartInput struct {
	Dir  string
	Name string
	// Repo names the service's repo, such as northgain/monorepo, and is empty for the repo Dir is in.
	Repo string
	// Yes restarts without asking, though running agents use the service.
	Yes bool
	// Ask is who confirms the stop. With none and no Yes, a restart that running agents would feel changes nothing.
	Ask Asker
	// Progress may be nil.
	Progress Progress
}

// Run stops the service, then starts it, asking first when running agents use it.
func (r Restart) Run(ctx context.Context, in RestartInput) (Result, error) {
	return r.Services.run(ctx, r.Checkout, run{Kind: restarting, Dir: in.Dir, Name: in.Name, Repo: in.Repo, Yes: in.Yes, Ask: in.Ask, Progress: in.Progress})
}
