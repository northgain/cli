package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// HubLister reads every container and network ng labelled, every hub's among them, and asks Docker whether it answers.
type HubLister interface {
	ListAgents(ctx context.Context) ([]ng.AgentContainer, error)
	Networks(ctx context.Context) ([]string, error)
	Probe(ctx context.Context) (ng.Probe, error)
}

// HubStatus says how this ng's hub stands, which other builds' hubs Docker holds, and which other builds' LaunchAgents this Mac does.
type HubStatus struct {
	Hub          ng.Hub
	Containers   HubLister
	LaunchAgents LaunchAgents
}

// HubStatusInput asks for the hub.
type HubStatusInput struct{}

// HubStatusResult is how the hub stands. Its state is ng.HubUnknown, and its problem Docker's, when Docker did not answer.
type HubStatusResult struct {
	Report ng.HubReport
}

// Run asks Docker before it lists anything of Docker's, so a Docker that is not running is said in the words setup uses.
// The LaunchAgents are listed whether or not Docker answers.
func (s HubStatus) Run(ctx context.Context, _ HubStatusInput) (HubStatusResult, error) {
	installed, err := s.LaunchAgents.Launchd.Installed(ctx)
	if err != nil {
		return HubStatusResult{}, err //nolint:wrapcheck // the adapter says what it looked for
	}
	launchAgents := s.LaunchAgents.Where.Others(s.LaunchAgents.Own, installed)
	if check := ng.CheckDocker(probe(ctx, s.Containers)); check.State != ng.CheckOK {
		report := ng.HubReport{Container: s.Hub.Container, Volume: s.Hub.Volume, State: ng.HubUnknown, Wanted: s.Hub.Version, Problem: &check.Diagnostic, LaunchAgents: launchAgents}
		return HubStatusResult{Report: report}, nil
	}
	containers, err := s.Containers.ListAgents(ctx)
	if err != nil {
		return HubStatusResult{}, fmt.Errorf("look at the hub: %w", err)
	}
	networks, err := s.Containers.Networks(ctx)
	if err != nil {
		return HubStatusResult{}, fmt.Errorf("look at the hub: %w", err)
	}
	report := s.Hub.Report(s.Hub.Found(containers))
	report.Others, report.LaunchAgents = s.Hub.Others(containers, networks), launchAgents
	return HubStatusResult{Report: report}, nil
}
