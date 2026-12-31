// Package message holds what agents do through the hub to reach one another.
package message

import (
	"context"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// Teams knows which orchestrator each worker has.
type Teams interface {
	OrchestratorOf(ctx context.Context, worker string) (string, bool, error)
	WorkersOf(ctx context.Context, orchestrator string) ([]string, error)
}

// Siblings says who an agent may reach through the hub.
type Siblings struct {
	Teams Teams
}

// SiblingsInput names the caller, as the hub knows it from its token.
type SiblingsInput struct {
	Caller ng.HubAgent
}

// SiblingsResult is the caller's orchestrator, if it is a worker that has one, and the other workers of its team.
type SiblingsResult struct {
	Orchestrator string
	Workers      []string
}

// Run finds the caller's team: an orchestrator's workers, or a worker's orchestrator and that orchestrator's other workers.
func (s Siblings) Run(ctx context.Context, in SiblingsInput) (SiblingsResult, error) {
	if in.Caller.Role == ng.RoleOrchestrator {
		workers, err := s.Teams.WorkersOf(ctx, in.Caller.Target)
		if err != nil {
			return SiblingsResult{}, fmt.Errorf("list the workers of orchestrator %s: %w", in.Caller.Target, err)
		}
		return SiblingsResult{Workers: workers}, nil
	}
	orchestrator, found, err := s.Teams.OrchestratorOf(ctx, in.Caller.Target)
	if err != nil {
		return SiblingsResult{}, fmt.Errorf("find the orchestrator of worker %s: %w", in.Caller.Target, err)
	}
	if !found {
		return SiblingsResult{}, nil
	}
	team, err := s.Teams.WorkersOf(ctx, orchestrator)
	if err != nil {
		return SiblingsResult{}, fmt.Errorf("list the team of worker %s: %w", in.Caller.Target, err)
	}
	others := slices.DeleteFunc(team, func(worker string) bool { return worker == in.Caller.Target })
	return SiblingsResult{Orchestrator: orchestrator, Workers: others}, nil
}

// Reaches reports whether target is on the team: the caller's orchestrator or one of the workers listed.
func (r SiblingsResult) Reaches(target string) bool {
	return target != "" && (target == r.Orchestrator || slices.Contains(r.Workers, target))
}

// reaches reports whether the caller may reach target, by the team Siblings finds.
func reaches(ctx context.Context, teams Teams, caller ng.HubAgent, target string) (bool, error) {
	team, err := Siblings{Teams: teams}.Run(ctx, SiblingsInput{Caller: caller})
	if err != nil {
		return false, err
	}
	return team.Reaches(target), nil
}
