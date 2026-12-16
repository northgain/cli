package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/brain"
)

// Brain is what the brain commands are given: their use cases, and the settings cmd/ng read.
type Brain struct {
	Sync brain.Sync
	Repo string
	Dir  string
	// Problem is why the settings could not be read. A brain command fails with it and does nothing.
	Problem error
}

func newBrainCommand(b Brain) *cobra.Command {
	return newGroupCommand("brain", "Work with the brain, the cards every NorthGain repo shares", newBrainSyncCommand(b))
}
