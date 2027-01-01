package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// UserStops is ng's record, on this Mac and out of every agent's reach, of which agents the user stopped.
type UserStops interface {
	// UserStop is nil when there is no record of target.
	UserStop(ctx context.Context, target string) (*ng.UserStop, error)
	SaveUserStop(ctx context.Context, target string, token ng.TokenHash) error
	ForgetUserStop(ctx context.Context, target string) error
}

// userStopOf never fails for a record ng cannot read, which holds back an orchestrator and never the user.
func userStopOf(ctx context.Context, stops UserStops, target string) (*ng.UserStop, error) {
	stop, err := stops.UserStop(ctx, target)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("snapshot: %w", ctx.Err())
	}
	if err != nil {
		return &ng.UserStop{Unread: true}, nil
	}
	return stop, nil
}

// recordUserStop only warns when it cannot, so the user's stop still stops the agent.
func recordUserStop(ctx context.Context, stops UserStops, found ng.Agent) (*ng.Diagnostic, error) {
	return failedWith(ctx, stops.SaveUserStop(ctx, found.Target, found.HubToken), ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Summary:  "ng could not record that you stopped " + found.Named() + ", so an orchestrator it belongs to may start it again",
		Fix:      found.StopCommand(),
	})
}

// forgetUserStop only warns when it cannot, since what is left holds back no one but an orchestrator.
func forgetUserStop(ctx context.Context, stops UserStops, found ng.Agent) (*ng.Diagnostic, error) {
	return failedWith(ctx, stops.ForgetUserStop(ctx, found.Target), ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Summary:  "ng could not forget that the user once stopped " + found.Named() + ", so an orchestrator it belongs to may not start it",
	})
}
