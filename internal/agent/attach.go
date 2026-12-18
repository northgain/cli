package agent

import (
	"context"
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

// Run attaches only to a harness that runs, in a container ng made for the agent, and changes nothing.
func (a Attach) Run(ctx context.Context, in AttachInput) (AttachResult, error) {
	if refused := ng.CheckTarget(in.Target); refused != nil {
		return AttachResult{Diagnostics: []ng.Diagnostic{*refused}}, nil
	}
	found, refused, err := a.find(ctx, in.Target)
	if err != nil || refused != nil {
		return refusedAttach(refused), err
	}
	result := AttachResult{Agent: found}
	container := found.Container()
	attachErr := a.Terminal.Attach(ctx, container)
	if ctx.Err() != nil {
		return result, fmt.Errorf("attach to %s: %w", found.Named(), ctx.Err())
	}
	// The harness quitting ends the attach, whatever docker made of its container stopping beneath it.
	runs, err := a.Status.HarnessRuns(ctx, container)
	switch {
	case err == nil && !runs:
		result.Diagnostics = append(result.Diagnostics, ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonNotRunning,
			Summary:  found.Harness + " quit, so " + found.Named() + " stopped",
			Detail:   "its tmux session ended while the terminal was on it",
			Fix:      found.StartCommand(),
		})
		return result, nil
	case attachErr != nil:
		return result, attachErr //nolint:wrapcheck // the adapter names the container
	}
	return result, nil
}

// find is the agent named target when its harness runs, or the diagnostic that says why it cannot be attached to.
func (a Attach) find(ctx context.Context, target string) (ng.Agent, *ng.Diagnostic, error) {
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
		container := ng.Agent{Target: target}
		return ng.Agent{}, &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonUnusable,
			Summary:  container.Container() + " is labelled as agent " + target + ", and its other labels are not an agent's",
			Detail:   "ng cannot tell its kind or harness",
			Fix:      container.RemoveCommand(),
		}, nil
	}
	if state != ng.ContainerRunning {
		return ng.Agent{}, &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonNotRunning,
			Summary:  found.Named() + " is stopped",
			Detail:   "its container does not run",
			Fix:      found.StartCommand(),
		}, nil
	}
	runs, err := a.Status.HarnessRuns(ctx, found.Container())
	switch {
	case err != nil:
		return ng.Agent{}, nil, err //nolint:wrapcheck // the adapter names the container
	case !runs:
		return ng.Agent{}, &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonNotRunning,
			Summary:  found.Harness + " does not run in " + found.Named(),
			Detail:   "its tmux session is gone: the harness quit, or has not started yet",
			Fix:      found.StartCommand(),
		}, nil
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

func refusedAttach(refused *ng.Diagnostic) AttachResult {
	if refused == nil {
		return AttachResult{}
	}
	return AttachResult{Diagnostics: []ng.Diagnostic{*refused}}
}

// Failed reports whether a diagnostic stopped the attach.
func (r AttachResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}
