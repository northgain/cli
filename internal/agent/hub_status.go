package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// HubLister reads every container ng labelled, every hub's among them, and asks Docker whether it answers.
type HubLister interface {
	ListAgents(ctx context.Context) ([]ng.AgentContainer, error)
	Probe(ctx context.Context) (ng.Probe, error)
}

// HubStatus says how this ng's hub stands, and which other builds' hubs Docker holds.
type HubStatus struct {
	Hub        ng.Hub
	Containers HubLister
}

// HubStatusInput asks for the hub.
type HubStatusInput struct{}

// HubStatusResult is how the hub stands. Its state is ng.HubUnknown when Docker did not answer.
type HubStatusResult struct {
	Report ng.HubReport
	// Diagnostics is what is wrong, with its fix: Docker, or the hub.
	Diagnostics []ng.Diagnostic
}

// Run asks Docker first, so a Docker that is not running is said in the words setup uses.
func (s HubStatus) Run(ctx context.Context, _ HubStatusInput) (HubStatusResult, error) {
	asking, cancel := context.WithTimeout(ctx, mostReading)
	found, err := s.Containers.Probe(asking)
	cancel()
	if check := ng.CheckDocker(ng.ProbeOf(found, err, mostReading)); check.State != ng.CheckOK {
		report := ng.HubReport{Container: s.Hub.Container, Volume: s.Hub.Volume, Wanted: s.Hub.Version, Problem: &check.Diagnostic}
		return HubStatusResult{Report: report, Diagnostics: listed(report.Problem)}, nil
	}
	containers, err := s.Containers.ListAgents(ctx)
	if err != nil {
		return HubStatusResult{}, fmt.Errorf("look at the hub: %w", err)
	}
	report := s.Hub.Report(s.Hub.Found(containers))
	report.Others = s.Hub.Others(containers)
	return HubStatusResult{Report: report, Diagnostics: listed(report.Problem)}, nil
}
