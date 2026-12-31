package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/service"
)

func newServiceStopCommand(services ServiceCommands, s screen) *cobra.Command {
	var repo string
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "stop <name>",
		Short: "Stop a shared service and keep its data",
		Long: "Stop a shared service's container, and keep it and its volumes, so the next start has its data.\n" +
			"Each repo runs its own services. The service is the repo's this folder is in, or the one --repo names from any folder.\n\n" +
			"It asks first when running agents use the service, naming them, unless --yes is given.\n" +
			"Stopping a service that is stopped or missing changes nothing.\n" +
			"A repo named with --repo that has no such service is refused, listing the repos running it.",
		Args: exactArgs("a service's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, asJSON)
			result, err := services.Stop.Run(cmd.Context(), service.StopInput{Dir: services.Dir, Name: args[0], Repo: repo, Yes: yes, Ask: ask.orNone()})
			return respondService(cmd, serviceResponse{result: result, err: err, asJSON: asJSON, ask: ask})
		},
	}
	addRepoFlag(cmd, &repo)
	cmd.Flags().BoolVar(&yes, "yes", false, "Stop without asking, though agents use it")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}
