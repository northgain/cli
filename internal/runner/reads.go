package runner

import (
	"context"
	"errors"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// mostReading is how long one read may take, since Docker can hang and a read that never ends would keep its orchestrator from reading again.
// A stopped worker's repos are copied one after another, a large one for over a minute.
const mostReading = 15 * time.Minute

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
	case ng.RequestChildren:
		answer, err = r.readChildren(ctx, request)
	default:
		return cannot(request), nil
	}
	return answer, err
}

// tell words each problem a read met for its orchestrator, in place, and returns what only the user can read of them.
func tell(problems []ng.Diagnostic) error {
	var met []error
	for i, problem := range problems {
		problems[i] = ng.ReadProblem(problem)
		if problems[i] != problem && problems[i].Fix != "" {
			met = append(met, errors.New(problem.Summary+": "+problem.Detail))
		}
	}
	return errors.Join(met...)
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
	// A repo that could not be read stops none of the others from being shown.
	if err == nil && (len(result.Repos) > 0 || !ng.Stopped(result.Diagnostics)) {
		answer.Changes = ng.ChangesOf(result.Repos)
	}
	return answer, err //nolint:wrapcheck // the use case says what it was doing
}

func (r Runner) readChildren(ctx context.Context, request ng.HubRequest) (ng.RequestAnswer, error) {
	result, err := r.Children.Run(ctx, agent.ChildrenInput{For: request})
	return ng.RequestAnswer{Problems: result.Diagnostics, Children: result.Found}, err //nolint:wrapcheck // the use case says what it was doing
}
