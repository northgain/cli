package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

// HubRequests is what an ng run reads and changes of an orchestrator's request in the hub's store while it carries it out.
type HubRequests interface {
	TakeRequest(ctx context.Context, key string, needsYes bool, at time.Time) (ng.HubRequest, bool, error)
	BeginRequest(ctx context.Context, key string, run ng.WorkerRun, at time.Time) (ng.RequestStanding, bool, error)
	ShowRequest(ctx context.Context, key, shown string, at time.Time) error
	LinkWorker(ctx context.Context, key string, token ng.TokenHash, at time.Time) (bool, error)
	AnswerRequest(ctx context.Context, key, answer string, at time.Time) (bool, error)
}

// HubApprovals is the requests that wait for the user in the hub's store, which only the user's ng on the Mac reads and answers.
type HubApprovals interface {
	Approvals(ctx context.Context, at time.Time) ([]ng.Approval, error)
	DecideRequest(ctx context.Context, key string, yes bool, at time.Time) (bool, error)
}

// newHubRequestCommand holds the commands the ng on the Mac runs in the hub's container to carry out an orchestrator's request, or to keep the user's answer to one.
func newHubRequestCommand(open OpenHubStore, now func() time.Time) *cobra.Command {
	cmd := newGroupCommand("request", "Carry out an orchestrator's request in the hub's store",
		newHubRequestTakeCommand(open, now), newHubRequestBeginCommand(open, now), newHubRequestShowCommand(open, now), newHubRequestLinkCommand(open, now), newHubRequestAnswerCommand(open, now),
		newHubRequestWaitingCommand(open, now), newHubRequestDecideCommand(open, now))
	cmd.Hidden = true
	return cmd
}

// requestStep is a command named name that does run to the request whose key it is given, in the hub's store.
func requestStep(open OpenHubStore, name, short string, run func(cmd *cobra.Command, requests HubStore, key string) error) *cobra.Command {
	cmd := &cobra.Command{
		Use:    name + " <key>",
		Short:  short,
		Args:   exactArgs("a request's key", 1),
		Hidden: true,
	}
	store := storeFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !ng.IsRequestKey(args[0]) {
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q is not a request's key", args[0])}
		}
		if err := requireStore(cmd, *store); err != nil {
			return err
		}
		return open(cmd.Context(), *store, func(requests HubStore) error { return run(cmd, requests, args[0]) })
	}
	return cmd
}

// errNotTaken ends a step on a request that is closed, or that the store does not have.
var errNotTaken = errors.New("no open request has that key")
