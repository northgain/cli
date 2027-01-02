// Package request holds what an orchestrator does through the hub to have the Mac act on its workers.
package request

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	// lookEvery is how often the store is looked at for an answer.
	lookEvery = 250 * time.Millisecond
	// mostAsking ends a call a little before the harness would give up on it, so it ends with words.
	mostAsking = ng.MostHubCall - time.Minute
)

// Workers knows an orchestrator's workers.
type Workers interface {
	WorkersOf(ctx context.Context, orchestrator string) ([]string, error)
}

// Requests keeps each request until ng run answers it.
type Requests interface {
	// AddRequest returns the request as kept, or the one before it for the same worker when that is identical, and open or with an answer no call heard.
	AddRequest(ctx context.Context, request ng.HubRequest) (ng.HubRequest, error)
	Request(ctx context.Context, key string) (ng.HubRequest, bool, error)
	// Starting reports whether the orchestrator of that token has an open request to start worker.
	Starting(ctx context.Context, orchestrator ng.TokenHash, worker string) (bool, error)
	// WithdrawRequest reports false for a request an ng run took.
	WithdrawRequest(ctx context.Context, key string) (bool, error)
	// HearAnswer records that a call got the answer, so a later one asks anew.
	HearAnswer(ctx context.Context, key string) error
}

// Waiting counts the calls that wait for an answer, by who made them, reads apart from the rest. Its zero value is ready to use.
type Waiting struct {
	mu    sync.Mutex
	calls map[waiters]int
}

type waiters struct {
	caller string
	reads  bool
}

func (w *Waiting) add(caller string, action ng.RequestAction) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	same := waiters{caller: caller, reads: action.Reads()}
	if w.calls[same] >= action.MostOpen() {
		return false
	}
	if w.calls == nil {
		w.calls = map[waiters]int{}
	}
	w.calls[same]++
	return true
}

func (w *Waiting) done(caller string, action ng.RequestAction) {
	w.mu.Lock()
	defer w.mu.Unlock()
	same := waiters{caller: caller, reads: action.Reads()}
	if w.calls[same]--; w.calls[same] == 0 {
		delete(w.calls, same)
	}
}

// Ask asks ng run on the Mac to start, stop, restart, remove or read a worker, or read the children of its own ticket, and waits for its answer.
type Ask struct {
	Workers  Workers
	Requests Requests
	Waiting  *Waiting
	Now      func() time.Time
}

// AskInput names the caller, as the hub knows it from its token, and what it asks for.
type AskInput struct {
	Caller ng.HubAgent
	// Worker is the worker it is about, and the caller itself for an action that is about who asks.
	Worker string
	Action ng.RequestAction
	// Details is a start's choices.
	Details ng.StartDetails
	// UserAgreed means the caller says the user agreed to start a worker they had stopped.
	UserAgreed bool
	// Discard is the ID of the lost work a removal may throw away.
	Discard string
	// Before is the ID of the entry of a worker's log that the page before ended with.
	Before string
	// Stopping is closed once the hub is told to stop, which ends the wait and not the request.
	Stopping <-chan struct{}
}

// Run refuses what ng cannot use, keeps the request and waits for its answer. A request no ng run takes in ng.UntakenFor is withdrawn, so it is not carried out long after.
// One the user has to say yes to ends the call as soon as they are asked, and stays open.
func (a Ask) Run(ctx context.Context, in AskInput) (ng.RequestAnswer, error) {
	refused, err := a.refused(ctx, in)
	if err != nil {
		return ng.RequestAnswer{}, err
	}
	if refused != nil {
		return ng.RequestAnswer{Problems: []ng.Diagnostic{*refused}}, nil
	}
	request := ng.HubRequest{
		Key: newKey(), Orchestrator: in.Caller.Target, OrchestratorToken: in.Caller.TokenHash, Worker: in.Worker, Action: in.Action, MadeAt: a.Now(),
	}
	switch in.Action {
	case ng.RequestStart:
		request.Details, request.UserAgreed = in.Details.Encode(), in.UserAgreed
	case ng.RequestRemove:
		request.Details = ng.RemoveDetails{Discard: in.Discard}.Encode()
	case ng.RequestLogs:
		request.Details = ng.LogDetails{Before: in.Before}.Encode()
	}
	// Identical calls that do not read share one request, so the limit on requests does not hold them back.
	if !a.Waiting.add(in.Caller.Target, in.Action) {
		return ng.RequestAnswer{}, ng.ErrTooManyWaiting
	}
	defer a.Waiting.done(in.Caller.Target, in.Action)
	kept, err := a.Requests.AddRequest(ctx, request)
	if err != nil {
		return ng.RequestAnswer{}, fmt.Errorf("keep the request: %w", err)
	}
	answer, err := a.wait(ctx, kept, in.Stopping)
	if err == nil && kept.State == ng.RequestAnswered {
		answer.Problems = append(answer.Problems, ng.AnsweredBefore(in.Worker))
	}
	return answer, err
}

// refused checks the worker of a stop, a restart or a read here too, so a request that cannot be carried out never waits for ng run.
// A worker still being started is not its orchestrator's yet, so a stop or a restart of it waits its turn after the start. A read waits for nothing.
func (a Ask) refused(ctx context.Context, in AskInput) (*ng.Diagnostic, error) {
	if refused := in.Details.Check(in.Worker); refused != nil {
		return refused, nil
	}
	if in.Action == ng.RequestStart || in.Action.AboutAsker() {
		return nil, nil
	}
	switch in.Action {
	case ng.RequestRemove:
		// The hub forgets a worker before its removal is answered, and the same call made again is to join that one. The Mac checks whose it is.
		return ng.DiscardRefused(in.Discard), nil
	case ng.RequestLogs:
		if refused := (ng.LogDetails{Before: in.Before}).Check(); refused != nil {
			return refused, nil
		}
	}
	workers, err := a.Workers.WorkersOf(ctx, in.Caller.Target)
	if err != nil {
		return nil, fmt.Errorf("list the workers of %s: %w", in.Caller.Target, err)
	}
	switch {
	case slices.Contains(workers, in.Worker):
		return nil, nil
	case in.Action.Reads():
		return ng.NotYourWorker(in.Worker), nil
	}
	starting, err := a.Requests.Starting(ctx, in.Caller.TokenHash, in.Worker)
	if err != nil || starting {
		return nil, err //nolint:wrapcheck // the store says what it was doing
	}
	return ng.NotYourWorker(in.Worker), nil
}

func (a Ask) wait(ctx context.Context, request ng.HubRequest, stopping <-chan struct{}) (ng.RequestAnswer, error) {
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	for since := a.Now(); ; {
		found, there, err := a.Requests.Request(ctx, request.Key)
		switch {
		case err != nil:
			return ng.RequestAnswer{}, fmt.Errorf("look for the answer: %w", err)
		case !there:
			return ng.RequestAnswer{}, ng.ErrRequestGone
		case found.State == ng.RequestAnswered:
			answer, err := ng.ParseRequestAnswer(found.Answer)
			if err != nil {
				return ng.RequestAnswer{}, fmt.Errorf("read the answer: %w", err)
			}
			if err := a.Requests.HearAnswer(ctx, request.Key); err != nil {
				return ng.RequestAnswer{}, fmt.Errorf("record that the answer was heard: %w", err)
			}
			return answer, nil
		case found.Approval != "":
			// The user may take all night, and a harness that waits for a tool cannot be woken. The hub tells it what came of the request.
			return ng.RequestAnswer{Problems: []ng.Diagnostic{ng.AwaitsUser(found)}}, nil
		case found.State == ng.RequestWithdrawn:
			return ng.RequestAnswer{Problems: []ng.Diagnostic{ng.Untaken()}}, nil
		case found.State == ng.RequestWaiting && a.Now().Sub(found.MadeAt) >= ng.UntakenFor:
			// The next look says whether it was withdrawn, or taken just before.
			if _, err := a.Requests.WithdrawRequest(ctx, request.Key); err != nil {
				return ng.RequestAnswer{}, fmt.Errorf("withdraw the request: %w", err)
			}
			continue
		case a.Now().Sub(since) >= mostAsking:
			return ng.RequestAnswer{}, ng.ErrStillAsked
		}
		select {
		case <-ctx.Done():
			return ng.RequestAnswer{}, fmt.Errorf("wait for the answer: %w", ctx.Err())
		case <-stopping:
			return ng.RequestAnswer{}, ng.ErrStillAsked
		case <-look.C:
		}
	}
}

// newKey is random, so no agent can guess the key of another's request.
func newKey() string {
	key := make([]byte, 16)
	// It never fails: it ends the program when the system has no randomness.
	_, _ = rand.Read(key)
	return hex.EncodeToString(key)
}
