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
// The LaunchAgents are listed whether or not Docker answers, and a folder of them that ng cannot read hides nothing of the hub.
func (s HubStatus) Run(ctx context.Context, _ HubStatusInput) (HubStatusResult, error) {
	report, err := s.report(ctx)
	if err != nil {
		return HubStatusResult{}, err
	}
	installed, err := s.LaunchAgents.Launchd.Installed(ctx)
	if ctx.Err() != nil {
		return HubStatusResult{}, fmt.Errorf("list the LaunchAgents: %w", ctx.Err())
	}
	if err != nil {
		report.LaunchAgentsProblem = &ng.Diagnostic{Severity: ng.SeverityWarning, Reason: ng.ReasonCheckFailed, Summary: "ng could not list the LaunchAgents other builds left", Detail: ng.Printable(err.Error())}
	}
	report.LaunchAgents = s.LaunchAgents.Place.Others(s.LaunchAgents.Own, installed)
	return HubStatusResult{Report: report}, nil
}

func (s HubStatus) report(ctx context.Context) (ng.HubReport, error) {
	if check := ng.CheckDocker(probe(ctx, s.Containers)); check.State != ng.CheckOK {
		return ng.HubReport{Container: s.Hub.Container, Volume: s.Hub.Volume, State: ng.HubUnknown, Wanted: s.Hub.Version, Problem: &check.Diagnostic}, nil
	}
	containers, err := s.Containers.ListAgents(ctx)
	if err != nil {
		return ng.HubReport{}, fmt.Errorf("look at the hub: %w", err)
	}
	networks, err := s.Containers.Networks(ctx)
	if err != nil {
		return ng.HubReport{}, fmt.Errorf("look at the hub: %w", err)
	}
	report := s.Hub.Report(s.Hub.Found(containers))
	report.Others = s.Hub.Others(containers, networks)
	return report, nil
}
