package service

import (
	"context"
)

// Start starts a service from its folder in a checkout, making its network, volumes and container when they are missing,
// then waits for its ng-service to say ready.
type Start struct {
	Checkout Checkout
	Services Services
}

// StartInput is the service to start, and the folder its copies are looked for in, and below.
type StartInput struct {
	Dir  string
	Name string
	// Repo names the service's repo, such as northgain/monorepo, and is empty for the repo Dir is in.
	Repo string
	// Progress may be nil.
	Progress Progress
}

// Run starts the service, or only asks a running one whether it is ready.
func (s Start) Run(ctx context.Context, in StartInput) (Result, error) {
	return s.Services.run(ctx, s.Checkout, run{Kind: starting, Dir: in.Dir, Name: in.Name, Repo: in.Repo, Progress: in.Progress})
}
