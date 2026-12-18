package agent

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/northgain/cli/internal/ng"
)

// lockAgent takes the agent's lock, or says another ng holds it.
func lockAgent(ctx context.Context, locks Locks, target string) (io.Closer, *ng.Diagnostic, error) {
	release, taken, err := locks.Take(ctx, target)
	switch {
	case err != nil:
		return nil, nil, fmt.Errorf("lock: %w", err)
	case !taken:
		return nil, &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonAlreadyExists,
			Summary:  "Another ng is already changing " + target,
			Detail:   "ng changes one agent from one place at a time",
			Fix:      "wait for it to finish, then run this again",
		}, nil
	}
	return release, nil, nil
}

// unlock releases what lockAgent took. A failure to is added to err, so it is reported but never hides the run's own error.
func unlock(release io.Closer, err *error) {
	if closeErr := release.Close(); closeErr != nil {
		*err = errors.Join(*err, fmt.Errorf("unlock: %w", closeErr))
	}
}

func listed(d *ng.Diagnostic) []ng.Diagnostic {
	if d == nil {
		return nil
	}
	return []ng.Diagnostic{*d}
}

// findAgent finds the agent named target by its container. When the container's labels are not an agent's,
// labelled is false and the agent is its target alone.
func findAgent(ctx context.Context, containers Containers, target string) (found ng.Agent, labelled bool, state ng.ContainerState, err error) {
	state, labels, err := containers.FindAgent(ctx, target)
	if err != nil {
		return ng.Agent{}, false, ng.ContainerMissing, err //nolint:wrapcheck // the adapter names the agent
	}
	found, labelled = ng.AgentFromLabels(labels)
	if !labelled {
		found = ng.Agent{Target: target}
	}
	return found, labelled, state, nil
}
