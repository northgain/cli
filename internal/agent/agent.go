package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// lockAgent takes the agent's lock, or says another ng holds it.
func lockAgent(ctx context.Context, locks Locks, target string) (io.Closer, *ng.Diagnostic, error) {
	release, taken, err := locks.Take(ctx, target)
	switch {
	case err != nil:
		return nil, nil, fmt.Errorf("lock: %w", err)
	case !taken:
		held := ng.HeldElsewhere(target, "agent")
		return nil, &held, nil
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
func findAgent(ctx context.Context, containers Containers, target string) (found ng.Agent, labelled bool, container ng.AgentContainer, err error) {
	container, err = containers.FindAgent(ctx, target)
	if err != nil {
		return ng.Agent{}, false, ng.AgentContainer{}, err //nolint:wrapcheck // the adapter names the agent
	}
	found, labelled = ng.AgentFromLabels(container.Labels)
	if !labelled {
		found = ng.Agent{Target: target}
	}
	return found, labelled, container, nil
}

// findLabelled is the agent of wanted's name, of whatever kind its container's labels say, and the container's state,
// or the diagnostic that says why there is no such agent, with how to start one of wanted's kind.
func findLabelled(ctx context.Context, kinds Kinds, containers Containers, wanted ng.Agent) (ng.Agent, ng.ContainerState, *ng.Diagnostic, error) {
	target := wanted.Target
	if refused := ng.CheckTarget(target); refused != nil {
		return ng.Agent{}, ng.ContainerMissing, refused, nil
	}
	found, labelled, container, err := findAgent(ctx, containers, target)
	state := container.State
	switch {
	case err != nil:
		return ng.Agent{}, ng.ContainerMissing, nil, err
	case state == ng.ContainerMissing:
		refused, err := missing(ctx, kinds, wanted)
		return ng.Agent{}, ng.ContainerMissing, refused, err
	case !labelled:
		return ng.Agent{}, ng.ContainerMissing, unlabelled(target), nil
	}
	return found, state, nil, nil
}

// missing says how to start the agent as its kind, when ng can, with the kinds it can start.
func missing(ctx context.Context, kinds Kinds, wanted ng.Agent) (*ng.Diagnostic, error) {
	names, err := kinds.KindNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	refused := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotFound,
		Summary:  "No agent is named " + wanted.Target,
		Detail:   "the kinds on this Mac and built into ng are " + strings.Join(names, ", "),
		Fix:      ng.Agent{Kind: "<kind>", Target: wanted.Target}.StartCommand(),
	}
	if slices.Contains(names, wanted.Kind) {
		refused.Fix = wanted.StartCommand()
	}
	return &refused, nil
}

// unlabelled refuses a container ng labelled as the agent whose other labels it cannot read.
func unlabelled(target string) *ng.Diagnostic {
	named := ng.Agent{Target: target}
	return &ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  named.Container() + " is labelled as agent " + target + ", and its other labels are not an agent's",
		Detail:   "ng cannot tell its kind or harness",
		Fix:      named.RemoveCommand(),
	}
}
