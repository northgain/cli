package setup

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// ListSeeds lists the trackers ng ships, and where each stands on this Mac.
type ListSeeds struct {
	Seeds Seeds
}

// ListSeedsInput asks for nothing; every tracker ng ships is listed.
type ListSeedsInput struct{}

// ListSeedsResult is each tracker ng ships, in order.
type ListSeedsResult struct {
	Seeds []ng.TrackerSeed
}

// Run looks at each seed's files on this Mac. A file ng cannot use is listed with its problem.
func (l ListSeeds) Run(ctx context.Context, _ ListSeedsInput) (ListSeedsResult, error) {
	seeds, err := l.Seeds.TrackerSeeds(ctx)
	if err != nil {
		return ListSeedsResult{}, err //nolint:wrapcheck // the adapter says what it was finding
	}
	return ListSeedsResult{Seeds: seeds}, nil
}
