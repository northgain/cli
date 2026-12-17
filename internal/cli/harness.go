package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessCommand(m setup.Machine, s screen) *cobra.Command {
	return newGroupCommand("harness", "Manage the harnesses ng runs agents with",
		newHarnessAddCommand(setup.Add{Machine: m}, s), newHarnessDefaultCommand(setup.MakeDefault{Machine: m}),
		newHarnessLoginCommand(setup.Login{Machine: m}, s), newHarnessLogoutCommand(setup.Logout{Machine: m}, s),
		newHarnessLsCommand(setup.List{Machine: m}), newHarnessRmCommand(setup.Remove{Machine: m}, s))
}
