package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/service"
)

func newServiceStopCommand(services ServiceCommands, s screen) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "stop <name>",
		Short: "Stop a shared service and keep its data",
		Long: "Stop a shared service's container, and keep it and its volumes, so the next start has its data.\n\n" +
			"It asks first when running agents use the service, naming them, unless --yes is given.\n" +
			"Stopping a service that is stopped or missing changes nothing.",
		Args: exactArgs("a service's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, asJSON)
			result, err := services.Stop.Run(cmd.Context(), service.StopInput{Name: args[0], Yes: yes, Ask: ask.orNone()})
			return respondService(cmd, serviceResponse{result: result, err: err, asJSON: asJSON, ask: ask})
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Stop without asking, though agents use it")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON, and ask nothing")
	return cmd
}
