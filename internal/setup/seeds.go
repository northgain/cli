package setup

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Seeds is the trackers ng ships, as they are in the trackers folder on this Mac.
type Seeds interface {
	TrackerSeeds(ctx context.Context) ([]ng.TrackerSeed, error)
	// WriteSeedFile writes a missing file, or replaces one an older ng wrote. It reports false when it left the file alone.
	WriteSeedFile(ctx context.Context, name string) (written bool, err error)
}
