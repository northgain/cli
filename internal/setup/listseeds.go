package setup

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// ListSeeds lists the trackers ng ships, and where each stands on this Mac.
type ListSeeds struct {
	// Seeds is the files of the trackers ng ships.
	Seeds Shipped
}

// ListSeedsInput asks for nothing; every tracker ng ships is listed.
type ListSeedsInput struct{}

// ListSeedsResult is each tracker ng ships, in order.
type ListSeedsResult struct {
	Seeds []ng.TrackerSeed
}

// Run looks at the trackers' files on this Mac. A file ng cannot use is listed with its problem.
func (l ListSeeds) Run(ctx context.Context, _ ListSeedsInput) (ListSeedsResult, error) {
	files, err := l.Seeds.Find(ctx)
	if err != nil {
		return ListSeedsResult{}, fmt.Errorf("list the trackers ng ships: %w", err)
	}
	return ListSeedsResult{Seeds: ng.TrackerSeeds(files)}, nil
}
