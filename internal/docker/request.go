package docker

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// TakeRequest marks the request of that key taken in hub's store, and reads it. With needsYes one not begun yet waits for the user's yes, unless it only reads.
func (c CLI) TakeRequest(ctx context.Context, hub ng.Hub, key string, needsYes bool) (ng.HubRequest, error) {
	args := []string{"request", "take", key}
	if needsYes {
		args = append(args, "--needs-yes")
	}
	var request ng.HubRequest
	err := c.askHub(ctx, hub, command.Options{}, &request, args...)
	if err == nil {
		err = request.Check()
	}
	if err == nil && request.Key != key {
		err = errors.New("it gave another request")
	}
	if err != nil {
		return ng.HubRequest{}, fmt.Errorf("take a request from %s: %w", hub.Container, err)
	}
	return request, nil
}

// BeginRequest records in hub's store that the request of that key is being carried out, and how it finds its worker, and reads how it stands.
func (c CLI) BeginRequest(ctx context.Context, hub ng.Hub, key string, run ng.WorkerRun) (ng.RequestStanding, error) {
	args := []string{"request", "begin", key}
	if ran := ng.EncodeRun(run.Started); ran != "" {
		args = append(args, "--last-run", ran)
	}
	if run.Running {
		args = append(args, "--running")
	}
	var standing ng.RequestStanding
	if err := c.askHub(ctx, hub, command.Options{}, &standing, args...); err != nil {
		return ng.RequestStanding{}, fmt.Errorf("begin a request of %s: %w", hub.Container, err)
	}
	return standing, nil
}

// ShowRequest records in hub's store that the user is asked about the request of that key, and what they read. One shown before stays as it was.
func (c CLI) ShowRequest(ctx context.Context, hub ng.Hub, key string, shown ng.ApprovalDetails) error {
	if err := c.askHub(ctx, hub, command.Options{Input: shown.Encode()}, nil, "request", "show", key); err != nil {
		return fmt.Errorf("have a request of %s wait for the user: %w", hub.Container, err)
	}
	return nil
}

// HubApprovals is each request in hub's store that waits for the user's yes, oldest first.
func (c CLI) HubApprovals(ctx context.Context, hub ng.Hub) ([]ng.Approval, error) {
	waiting := []ng.Approval{}
	err := c.askHub(ctx, hub, command.Options{KeepAll: true}, &waiting, "request", "waiting")
	if err == nil {
		err = checkApprovals(waiting)
	}
	if err != nil {
		return nil, fmt.Errorf("list the requests of %s that wait for the user: %w", hub.Container, err)
	}
	return waiting, nil
}

func checkApprovals(waiting []ng.Approval) error {
	for _, one := range waiting {
		if err := one.Check(); err != nil {
			return err //nolint:wrapcheck // each caller says what it was doing
		}
	}
	return nil
}

// DecideRequest keeps the user's yes or no to the request of that key in hub's store. It reports false when the request does not wait for them any more.
func (c CLI) DecideRequest(ctx context.Context, hub ng.Hub, key string, yes bool) (bool, error) {
	var answer ng.DecideAnswer
	if err := c.askHub(ctx, hub, command.Options{}, &answer, "request", "decide", key, "--yes="+strconv.FormatBool(yes)); err != nil {
		return false, fmt.Errorf("answer a request of %s for the user: %w", hub.Container, err)
	}
	return answer.Decided, nil
}

// LinkWorker makes the worker that the request of that key made known to hub's store, by its token's hash, as the worker of who asked.
// It reports false when the store refuses: who asked is gone, or the worker has another orchestrator.
func (c CLI) LinkWorker(ctx context.Context, hub ng.Hub, key string, token ng.TokenHash) (bool, error) {
	var answer ng.LinkAnswer
	if err := c.askHub(ctx, hub, command.Options{}, &answer, "request", "link", key, "--token-hash", token.String()); err != nil {
		return false, fmt.Errorf("give a worker to its orchestrator in %s: %w", hub.Container, err)
	}
	return answer.Linked, nil
}

// AnswerRequest keeps answer in hub's store for the orchestrator that made the request of that key. An answer already there is kept.
func (c CLI) AnswerRequest(ctx context.Context, hub ng.Hub, key string, answer ng.RequestAnswer) error {
	if err := c.askHub(ctx, hub, command.Options{Input: answer.Encode()}, nil, "request", "answer", key); err != nil {
		return fmt.Errorf("answer a request of %s: %w", hub.Container, err)
	}
	return nil
}
