package runner

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// Requests takes and answers orchestrators' requests in the hub.
type Requests interface {
	// TakeRequest gives a request it gave before too, until it is answered. With needsYes one that does more than read, and was not begun, waits for the user's yes.
	TakeRequest(ctx context.Context, hub ng.Hub, key string, needsYes bool) (ng.HubRequest, error)
	AnswerRequest(ctx context.Context, hub ng.Hub, key string, answer ng.RequestAnswer) error
}

// job is how far the runner got with one request.
type job struct {
	// request is nil until the hub gave it.
	request *ng.HubRequest
	// answer is nil until the request was carried out, so that one the hub did not hear of is told again and never done again.
	answer   *ng.RequestAnswer
	answered bool
	// busy means a goroutine is taking, carrying out or answering it.
	busy     bool
	tryAfter time.Time
}

// listedRequests hears which requests are open and which of them wait for the user, and forgets every other that nothing is being done for.
func (l *loop) listedRequests(ctx context.Context, keys []string, approvals []ng.Approval) {
	l.openKeys, l.approvals = keys, approvals
	for key := range l.jobs {
		l.forget(key)
	}
	l.carryOut(ctx)
}

func (l *loop) forget(key string) {
	if !l.jobs[key].busy && !slices.Contains(l.openKeys, key) {
		delete(l.jobs, key)
		delete(l.failures, ofRequest+key)
	}
}

// mostTelling is how long one read or write of the hub's store may take, since Docker can hang.
const mostTelling = 30 * time.Second

// ofRequest and a request's key name its failures, which no agent's name can be.
const ofRequest = "/request/"

// carryOut takes the next step of each open request while the hub answers: requests are taken one at a time, and those for one worker carried out in the order they were made.
// A read waits for none of them, and none waits for it, since a start can take minutes and a read changes nothing.
func (l *loop) carryOut(ctx context.Context) {
	if l.closeHub == nil {
		return
	}
	now, workers := l.Now(), map[string]bool{}
	for _, key := range l.openKeys {
		j := l.jobs[key]
		if j == nil {
			j = &job{}
			l.jobs[key] = j
		}
		if j.request == nil {
			// Until it is taken no one knows whose worker it is for, so those after it wait.
			if !j.busy && !now.Before(j.tryAfter) {
				l.take(ctx, key, j)
			}
			return
		}
		// It holds back no other: each of those is refused, asked about or carried out as things stand.
		if !j.busy && l.waitsForUser(key, now) {
			continue
		}
		reads := j.request.Action.Reads()
		if j.answered || !reads && workers[j.request.Worker] {
			continue
		}
		if !reads {
			workers[j.request.Worker] = true
		}
		// Until the hub says whose each worker is, its orchestrator would be told it has none.
		if j.request.Action == ng.RequestWorkers && j.answer == nil && !l.heard {
			continue
		}
		if !j.busy && !now.Before(j.tryAfter) {
			l.advance(ctx, key, j)
		}
	}
}

// waitsForUser is false for a request the user had their time to answer, which is then closed as any other is refused.
func (l *loop) waitsForUser(key string, now time.Time) bool {
	return slices.ContainsFunc(l.approvals, func(a ng.Approval) bool { return a.Key == key && a.Answerable(now) })
}

// taken takes the request, which waits for the user when the settings file says so as it is taken.
// While that file cannot be read no one knows, so one that does more than read is refused, unless it was begun, or the user asked about it, before.
func (r Runner) taken(ctx context.Context, key string) (ng.HubRequest, *ng.RequestAnswer, error) {
	settings, unread := r.Settings.Agents(ctx)
	request, err := r.Requests.TakeRequest(ctx, r.Hub, key, unread != nil || settings.ApproveRequests)
	if err != nil || unread == nil || request.Action.Reads() || request.Approval != "" || request.Begun {
		return request, nil, err //nolint:wrapcheck // the adapter says what it was doing
	}
	r.Log.Error("a request was refused, since ng cannot read whether it waits for the user", "agent", request.Worker, "error", ng.CutLine(unread.Error(), mostSaid))
	return request, &ng.RequestAnswer{Problems: []ng.Diagnostic{ng.RequestFailed(request)}}, nil
}

func (l *loop) take(ctx context.Context, key string, j *job) {
	l.step(ctx, key, j, func() (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, mostTelling)
		defer cancel()
		request, refused, err := l.taken(ctx, key)
		return func() { j.request, j.answer = &request, refused }, err
	})
}

// advance carries the request out, or tells the hub the answer it has.
func (l *loop) advance(ctx context.Context, key string, j *job) {
	request, answer := *j.request, j.answer
	if answer != nil {
		l.step(ctx, key, j, func() (func(), error) {
			ctx, cancel := context.WithTimeout(ctx, mostTelling)
			defer cancel()
			err := l.Requests.AnswerRequest(ctx, l.Hub, key, *answer)
			return func() { j.answered = true }, err //nolint:wrapcheck // the adapter says what it was doing
		})
		return
	}
	known := l.workers
	l.step(ctx, key, j, func() (func(), error) {
		answer, failed, err := l.carry(ctx, request, known)
		return func() {
			j.answer = &answer
			// An orchestrator reads often, and a read changes nothing the user would look for in the log.
			if request.Action.Reads() {
				l.failed(ofRead+string(request.Action)+"/"+request.Worker, "could not read all an orchestrator asked for", failed, "orchestrator", request.Orchestrator, "agent", request.Worker)
				return
			}
			l.Log.Info("carried out a request", "orchestrator", request.Orchestrator, "action", string(request.Action), "agent", request.Worker, "done", !ng.Stopped(answer.Problems))
			if failed != nil {
				l.Log.Error("a request failed", "agent", request.Worker, "error", ng.CutLine(failed.Error(), mostSaid))
			}
		}, err
	})
}

// step runs do beside the loop, then has the loop call what it returned, or try again later when it failed.
func (l *loop) step(ctx context.Context, key string, j *job, do func() (func(), error)) {
	j.busy = true
	l.running.Go(func() {
		done, err := do()
		l.tell(ctx, func() {
			j.busy = false
			if errors.Is(err, agent.ErrWaitsForUser) {
				// Tried again in case the user said yes before the hub told of it as waiting.
				j.tryAfter = l.Now().Add(lookAgain)
				l.carryOut(ctx)
				return
			}
			l.failed(ofRequest+key, "a request could not be carried out yet; trying again", err)
			if err != nil {
				j.tryAfter = l.Now().Add(lookAgain)
			} else {
				done()
			}
			l.carryOut(ctx)
			l.forget(key)
		})
	})
}

// carry runs the use case a request asks for, given whose each worker is. A nil err means answer is final, and then failed is what went wrong that only the user can read of.
// A run that was cut short, or that the hub did not answer, is to be carried out again.
func (r Runner) carry(ctx context.Context, request ng.HubRequest, known []ng.HubWorker) (answer ng.RequestAnswer, failed, err error) {
	var met error
	switch request.Action {
	case ng.RequestStart, ng.RequestRestart:
		answer, failed = r.start(ctx, request)
	case ng.RequestStop:
		answer, failed = r.stop(ctx, request)
	case ng.RequestRemove:
		answer, failed = r.remove(ctx, request)
	case ng.RequestWorkers, ng.RequestLogs, ng.RequestDiff, ng.RequestChildren:
		answer, failed = r.read(ctx, request, known)
		met = tell(answer.Problems)
	default:
		answer = cannot(request)
	}
	if ctx.Err() != nil {
		return ng.RequestAnswer{}, nil, ctx.Err() //nolint:wrapcheck // only its end matters
	}
	if errors.Is(failed, agent.ErrHubUnreached) || errors.Is(failed, agent.ErrWaitsForUser) {
		return ng.RequestAnswer{}, nil, failed
	}
	if failed != nil {
		answer.Said = ""
		answer.Problems = append(answer.Problems, ng.RequestFailed(request))
	}
	return answer, errors.Join(failed, met), nil
}

func (r Runner) start(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	asked, refused := request.StartRequest()
	if refused != nil {
		return ng.RequestAnswer{Problems: []ng.Diagnostic{*refused}}, nil
	}
	result, err := r.Start.Run(ctx, agent.StartInput{Request: asked})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if err == nil && !result.Failed() {
		answer.Said = result.Agent.Started(result.Actions)
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}

func (r Runner) stop(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	result, err := r.Stop.Run(ctx, agent.StopInput{Target: request.Worker, For: &request})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if err == nil && !result.Failed() {
		answer.Said = result.Agent.Ended(ng.StopContainer, result.Found, result.Actions)
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}

func (r Runner) remove(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	result, err := r.Remove.Run(ctx, agent.RemoveInput{Target: request.Worker, For: &request})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if len(result.Lost.Repos) > 0 {
		answer.Lost = &result.Lost
	}
	for _, repo := range result.Lost.Repos {
		if repo.Unread != "" {
			r.Log.Warn("could not check a repo before a removal", "agent", request.Worker, "repo", repo.Repo, "said", ng.CutLine(repo.WhyUnread(), mostSaid))
		}
	}
	if err == nil && !result.Failed() {
		answer.Said = result.Agent.Ended(ng.RemoveContainer, result.Found, result.Actions)
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}

func cannot(request ng.HubRequest) ng.RequestAnswer {
	return ng.RequestAnswer{Problems: []ng.Diagnostic{{Severity: ng.SeverityError, Reason: ng.ReasonUnusable, Summary: "This ng run cannot " + string(request.Action) + " a worker"}}}
}
