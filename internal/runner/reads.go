package runner

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// mostReading is how long one read may take, since Docker can hang and a read that never ends would keep its orchestrator from reading again.
const mostReading = 5 * time.Minute

// read answers a request that only reads. What went wrong on this Mac is logged here, and left out of the answer.
func (r Runner) read(ctx context.Context, request ng.HubRequest, known []ng.HubWorker) (ng.RequestAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	var answer ng.RequestAnswer
	var err error
	switch request.Action {
	case ng.RequestWorkers:
		answer, err = r.readWorkers(ctx, request, known)
	case ng.RequestLogs:
		answer, err = r.readLogs(ctx, request)
	case ng.RequestDiff:
		answer, err = r.readDiff(ctx, request)
	default:
		return cannot(request), nil
	}
	for i, problem := range answer.Problems {
		told := ng.ReadProblem(problem)
		if told != problem && told.Fix != "" {
			r.Log.Warn("could not read all an orchestrator asked for", "orchestrator", request.Orchestrator, "agent", request.Worker, "problem", problem.Summary, "said", ng.CutLine(problem.Detail, mostSaid))
		}
		answer.Problems[i] = told
	}
	return answer, err
}

func (r Runner) readWorkers(ctx context.Context, request ng.HubRequest, known []ng.HubWorker) (ng.RequestAnswer, error) {
	result, err := r.Workers.Run(ctx, agent.WorkersInput{For: request, Known: known})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if err == nil && !ng.Stopped(result.Diagnostics) {
		answer.Team = &result.Team
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}

func (r Runner) readLogs(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	details, refused := request.LogDetails()
	if refused != nil {
		return ng.RequestAnswer{Problems: []ng.Diagnostic{*refused}}, nil
	}
	result, err := r.Logs.Run(ctx, agent.LogsInput{Target: request.Worker, For: &request, WithoutScreen: details.Before != ""})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if err != nil || ng.Stopped(result.Diagnostics) {
		return answer, err //nolint:wrapcheck // the use case says what it was doing
	}
	page, refused := ng.LogRead{Entries: result.Entries, Screen: result.Screen, LeftOut: result.LeftOut}.Page(details.Before)
	if refused != nil {
		answer.Problems = append(answer.Problems, *refused)
		return answer, nil
	}
	answer.Log = &page
	return answer, nil
}

func (r Runner) readDiff(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	result, err := r.Diff.Run(ctx, agent.DiffInput{Target: request.Worker, For: &request})
	answer := ng.RequestAnswer{Problems: result.Diagnostics}
	if err == nil && !ng.Stopped(result.Diagnostics) {
		answer.Changes = ng.ChangesOf(result.Repos)
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}
