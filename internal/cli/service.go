package cli

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
)

// errServiceStopped ends a service's run that stopped on a problem; the problem was already printed with its fix.
var errServiceStopped = errors.New("the service was not changed as asked")

// nothingStopped is what a stop or a restart the user declined says.
const nothingStopped = "Nothing stopped.\n"

// ServiceCommands is the service use cases, and the folder ng runs in, whose repo they act on and where a start looks for services' folders.
type ServiceCommands struct {
	Dir     string
	Start   service.Start
	Stop    service.Stop
	Restart service.Restart
}

func newServiceCommand(services ServiceCommands, s screen, now func() time.Time) *cobra.Command {
	return newGroupCommand("service", "Start and stop the shared services agents use",
		newServiceRestartCommand(services, s, now), newServiceStartCommand(services, s, now), newServiceStopCommand(services, s))
}

func addRepoFlag(cmd *cobra.Command, repo *string) {
	cmd.Flags().Func("repo", "The service's `owner/name` repo, in place of the one this folder is in", func(given string) error {
		// A script's unset variable must not act on this folder's repo.
		if given == "" {
			return errors.New("it names no repo")
		}
		*repo = given
		return nil
	})
}

// serviceSteps prints the steps of a service's start or restart.
type serviceSteps struct{ *stepPrinter[ng.ServiceAction] }

func (p serviceSteps) Planned(plan ng.ServicePlan) {
	p.steps = plan.Steps()
}

// serviceResponse is what a service's run ended with, and how to say it. ask and steps are nil when the command has none.
type serviceResponse struct {
	result service.Result
	err    error
	asJSON bool
	// started says a start or a restart, which ends ready, and not a stop.
	started bool
	ask     *terminalAsker
	steps   *stepPrinter[ng.ServiceAction]
}

// respondService ends ng service start, stop and restart: it prints what the run found and did, as JSON or as text.
func respondService(cmd *cobra.Command, r serviceResponse) error {
	if r.steps != nil {
		if failed := r.steps.failure(cmd, r.err); failed != nil {
			return failed
		}
	}
	return respondDiagnosed(cmd, r.err, false, r.result.Diagnostics, errServiceStopped, func(out io.Writer) error {
		if r.asJSON {
			return writeServiceJSON(out, r.result)
		}
		var text strings.Builder
		if r.steps != nil && len(r.steps.steps) > 0 {
			text.WriteString("\n")
		}
		writeDiagnostics(&text, r.result.Diagnostics)
		switch {
		case r.err != nil:
		case r.result.Declined:
			text.WriteString(nothingStopped)
		case r.result.Failed():
		case r.started:
			text.WriteString(r.result.Service.Started(r.result.Actions) + "\n")
		default:
			text.WriteString(r.result.Service.Stopped(r.result.Found, r.result.Actions) + "\n")
		}
		return writeAfterQuestions(out, r.ask, text.String())
	})
}

type serviceJSON struct {
	Service string `json:"service"`
	// Repo and Container are empty for a run that found no repo.
	Repo      string `json:"repo"`
	Container string `json:"container"`
	Image     string `json:"image,omitempty"`
	// From is the folder a start read the service from.
	From string `json:"from,omitempty"`
	// Found means the service had a container when the run began.
	Found       bool               `json:"found"`
	Actions     []ng.ServiceAction `json:"actions"`
	Users       []agentJSON        `json:"users"`
	Diagnostics []ng.Diagnostic    `json:"diagnostics"`
}

func writeServiceJSON(out io.Writer, result service.Result) error {
	users := make([]agentJSON, 0, len(result.Users))
	for _, user := range result.Users {
		users = append(users, newAgentJSON(user))
	}
	view := serviceJSON{
		Service: result.Service.Name, Repo: result.Service.Repo.Name, Image: result.Service.Image, From: result.From,
		Found: result.Found, Actions: orEmpty(result.Actions), Users: users, Diagnostics: orEmpty(result.Diagnostics),
	}
	if view.Repo != "" {
		view.Container = result.Service.Container()
	}
	return writeJSON(out, view)
}
