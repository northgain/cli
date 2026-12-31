package cli

import (
	"github.com/spf13/cobra"
)

func newHubCommand(serve ServeHub) *cobra.Command {
	return newGroupCommand("hub", "Run the hub agents reach one another through", newHubServeCommand(serve))
}
