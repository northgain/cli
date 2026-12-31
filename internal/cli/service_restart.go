package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
)

func newServiceRestartCommand(services ServiceCommands, s screen, now func() time.Time) *cobra.Command {
	var repo string
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "restart <name>",
		Short: "Stop a shared service, then start it",
		Long: "Stop a shared service, then start it from its folder .ng/services/<name>/ in this folder or below, as ng service start does.\n" +
			"The service is the repo's this folder is in, or the one --repo names, which must have a checkout here or below.\n" +
			"Nothing is stopped until the start is planned, so a service that could not start again is left running.\n\n" +
			"It asks first when running agents use the service, naming them, unless --yes is given.",
		Args: exactArgs("a service's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, asJSON)
			steps := serviceSteps{newStepPrinter[ng.ServiceAction](cmd, s, now, asJSON)}
			result, err := services.Restart.Run(cmd.Context(), service.RestartInput{
				Dir: services.Dir, Name: args[0], Repo: repo, Yes: yes, Ask: ask.orNone(), Progress: steps,
			})
			return respondService(cmd, serviceResponse{result: result, err: err, asJSON: asJSON, started: true, ask: ask, steps: steps.stepPrinter})
		},
	}
	addRepoFlag(cmd, &repo)
	cmd.Flags().BoolVar(&yes, "yes", false, "Restart without asking, though agents use it")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, the steps to stderr, and ask nothing")
	return cmd
}
