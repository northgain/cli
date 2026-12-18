package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Terminal is the user's terminal.
type Terminal interface {
	// Attach shows the harness in container on the terminal, and returns once the user detaches or the harness quits.
	Attach(ctx context.Context, container string) error
}

// Attach puts the user's terminal on an agent's harness, which keeps running once the user detaches.
type Attach struct {
	Kinds      Kinds
	Containers Containers
	Status     Status
	Terminal   Terminal
}

// AttachInput is the agent to attach to.
type AttachInput struct {
	Target string
}

// AttachResult is the agent attached to, and why no attach was made or how it ended.
type AttachResult struct {
	Agent ng.Agent
	// Diagnostics is why the attach was refused, or a warning that the harness quit while attached.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the attach.
func (r AttachResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// Run attaches only to a harness that runs, in a container ng made for the agent, and changes nothing.
func (a Attach) Run(ctx context.Context, in AttachInput) (AttachResult, error) {
	found, refused, err := a.find(ctx, in.Target)
	switch {
	case err != nil:
		return AttachResult{}, err
	case refused != nil:
		return AttachResult{Diagnostics: []ng.Diagnostic{*refused}}, nil
	}
	result := AttachResult{Agent: found}
	container := found.Container()
	attachErr := a.Terminal.Attach(ctx, container)
	if ctx.Err() != nil {
		return result, fmt.Errorf("attach to %s: %w", found.Named(), ctx.Err())
	}
	// The harness quitting ends the attach, whatever docker made of its container stopping beneath it.
	runs, err := a.stillRuns(ctx, found)
	switch {
	case err != nil:
		return result, errors.Join(attachErr, err)
	case !runs:
		quit := found.NotRunning(found.Harness+" quit, so "+found.Named()+" stopped", "its tmux session ended while the terminal was on it")
		quit.Severity = ng.SeverityWarning
		result.Diagnostics = append(result.Diagnostics, quit)
		return result, nil
	}
	return result, attachErr //nolint:wrapcheck // the adapter names the container
}

// stillRuns asks whether the harness runs once the attach has ended.
// A container that is stopping can refuse the question, so one that no longer runs counts as an answer.
func (a Attach) stillRuns(ctx context.Context, found ng.Agent) (bool, error) {
	runs, err := a.Status.HarnessRuns(ctx, found.Container())
	if err == nil {
		return runs, nil
	}
	state, _, findErr := a.Containers.FindAgent(ctx, found.Target)
	if findErr == nil && state != ng.ContainerRunning {
		return false, nil
	}
	return false, err //nolint:wrapcheck // the adapter names the container
}

// find is the agent named target when its harness runs, or the diagnostic that says why it cannot be attached to.
func (a Attach) find(ctx context.Context, target string) (ng.Agent, *ng.Diagnostic, error) {
	if refused := ng.CheckTarget(target); refused != nil {
		return ng.Agent{}, refused, nil
	}
	state, labels, err := a.Containers.FindAgent(ctx, target)
	if err != nil {
		return ng.Agent{}, nil, err //nolint:wrapcheck // the adapter names the agent
	}
	if state == ng.ContainerMissing {
		missing, err := a.missing(ctx, target)
		return ng.Agent{}, missing, err
	}
	found, ok := ng.AgentFromLabels(labels)
	if !ok {
		return ng.Agent{}, unlabelled(target), nil
	}
	switch state {
	case ng.ContainerRunning:
	case ng.ContainerStopped:
		stopped := found.NotRunning(found.Named()+" is stopped", "its container does not run")
		return ng.Agent{}, &stopped, nil
	default:
		return ng.Agent{}, &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonUnusable,
			Summary:  found.Named() + " cannot be attached to from where its container stands",
			Detail:   "its container is " + string(state),
		}, nil
	}
	runs, err := a.Status.HarnessRuns(ctx, found.Container())
	switch {
	case err != nil:
		return ng.Agent{}, nil, err //nolint:wrapcheck // the adapter names the container
	case !runs:
		gone := found.NotRunning(found.Harness+" does not run in "+found.Named(), "its tmux session is gone: the harness quit, or has not started yet")
		return ng.Agent{}, &gone, nil
	}
	return found, nil, nil
}

// missing says how to start the agent, with the kinds this Mac has.
func (a Attach) missing(ctx context.Context, target string) (*ng.Diagnostic, error) {
	kinds, err := a.Kinds.KindNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	missing := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotFound,
		Summary:  "No agent is named " + target,
		Detail:   "the kinds on this Mac are " + strings.Join(kinds, ", "),
		Fix:      ng.Agent{Kind: "<kind>", Target: target}.StartCommand(),
	}
	switch len(kinds) {
	case 0:
		missing.Detail, missing.Fix = "there is no kind of agent on this Mac", "ng setup"
	case 1:
		missing.Fix = ng.Agent{Kind: kinds[0], Target: target}.StartCommand()
	}
	return &missing, nil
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
