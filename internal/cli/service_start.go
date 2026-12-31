package cli

import (
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
)

func newServiceStartCommand(services ServiceCommands, s screen, now func() time.Time) *cobra.Command {
	var repo string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "start <name>",
		Short: "Start a shared service",
		Long: "Start a shared service, such as postgres-18, from its folder .ng/services/<name>/ in this folder or below.\n" +
			"Each repo runs its own services. The service is the repo's this folder is in, or the one --repo names,\n" +
			"which must have a checkout here or below.\n" +
			"Copies of it in several apps of the repo run once when they are the same, and are refused when they differ.\n\n" +
			"ng makes its container ng-service-<owner>-<repo>-<name> from the stock image its service.toml names, on the network agents use,\n" +
			"with a volume for each folder the image keeps its data in, copies its ng-service in, and waits for it to say ready.\n" +
			"A stopped service is started again with its data. One whose image or ports changed is made again, and keeps its data.\n" +
			"Starting a service that runs changes nothing.",
		Args: exactArgs("a service's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			steps := serviceSteps{newStepPrinter[ng.ServiceAction](cmd, s, now, asJSON)}
			result, err := services.Start.Run(cmd.Context(), service.StartInput{Dir: services.Dir, Name: args[0], Repo: repo, Progress: steps})
			return respondService(cmd, serviceResponse{result: result, err: err, asJSON: asJSON, started: true, steps: steps.stepPrinter})
		},
	}
	addRepoFlag(cmd, &repo)
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and the steps to stderr")
	return cmd
}
