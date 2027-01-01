package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// TakeRequest marks the request of that key taken in hub's store, and reads it.
func (c CLI) TakeRequest(ctx context.Context, hub ng.Hub, key string) (ng.HubRequest, error) {
	var request ng.HubRequest
	err := c.askHub(ctx, hub, command.Options{}, &request, "take", key)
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

// BeginRequest records in hub's store that the request of that key is being carried out, and when its worker last started, and reads how it stands.
func (c CLI) BeginRequest(ctx context.Context, hub ng.Hub, key string, lastRun time.Time) (ng.RequestStanding, error) {
	args := []string{"begin", key}
	if !lastRun.IsZero() {
		args = append(args, "--last-run", lastRun.UTC().Format(time.RFC3339Nano))
	}
	var standing ng.RequestStanding
	if err := c.askHub(ctx, hub, command.Options{}, &standing, args...); err != nil {
		return ng.RequestStanding{}, fmt.Errorf("begin a request of %s: %w", hub.Container, err)
	}
	return standing, nil
}

// LinkWorker makes the worker that the request of that key made known to hub's store, by its token's hash, as the worker of who asked.
// It reports false when the store refuses: who asked is gone, or the worker has another orchestrator.
func (c CLI) LinkWorker(ctx context.Context, hub ng.Hub, key string, token ng.TokenHash) (bool, error) {
	var answer struct {
		Linked bool `json:"linked"`
	}
	if err := c.askHub(ctx, hub, command.Options{}, &answer, "link", key, "--token-hash", token.String()); err != nil {
		return false, fmt.Errorf("give a worker to its orchestrator in %s: %w", hub.Container, err)
	}
	return answer.Linked, nil
}

// AnswerRequest keeps answer in hub's store for the orchestrator that made the request of that key. An answer already there is kept.
func (c CLI) AnswerRequest(ctx context.Context, hub ng.Hub, key string, answer ng.RequestAnswer) error {
	if err := c.askHub(ctx, hub, command.Options{Input: answer.Encode()}, nil, "answer", key); err != nil {
		return fmt.Errorf("answer a request of %s: %w", hub.Container, err)
	}
	return nil
}

// askHub runs an ng hub request command in hub's container, and reads the JSON it prints into into, unless that is nil.
func (c CLI) askHub(ctx context.Context, hub ng.Hub, opts command.Options, into any, args ...string) error {
	var flags []string
	if opts.Input != "" {
		flags = []string{"--interactive"}
	}
	result, err := c.runner.RunWithOptions(ctx, opts, "docker", inHubWith(flags, hub, append([]string{"request"}, args...)...)...)
	if err != nil {
		return result.Explain(err) //nolint:wrapcheck // each caller says what it was doing
	}
	if into == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(result.Stdout), into); err != nil {
		return fmt.Errorf("read what it printed: %w", err)
	}
	return nil
}
