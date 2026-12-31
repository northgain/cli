package setup

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// InstallTracker copies a tracker ng ships into the trackers folder on this Mac.
type InstallTracker struct {
	// Seeds is the files of the trackers ng ships.
	Seeds Shipped
}

// InstallTrackerInput names the tracker.
type InstallTrackerInput struct {
	// Tracker is the name of a tracker ng ships, such as github-projects.
	Tracker string
}

// InstallTrackerResult is the seed's files, each with what this run did to it.
type InstallTrackerResult struct {
	Seed ng.TrackerSeed
}

// Run writes each file of the seed that is missing and updates each an older ng wrote, leaving a file the user edited alone.
// A file ng cannot use stops it before it changes anything.
func (i InstallTracker) Run(ctx context.Context, in InstallTrackerInput) (InstallTrackerResult, error) {
	files, err := i.Seeds.Find(ctx)
	if err != nil {
		return InstallTrackerResult{}, fmt.Errorf("install %s: %w", in.Tracker, err)
	}
	seed, err := findSeed(ng.TrackerSeeds(files), in.Tracker)
	if err != nil {
		return InstallTrackerResult{}, err
	}
	for _, file := range seed.Files {
		if file.Problem != "" {
			return InstallTrackerResult{}, fmt.Errorf("install %s: ng cannot use %s: %s", seed.Name, file.Path, file.Problem)
		}
	}
	result := InstallTrackerResult{Seed: seed}
	for n, file := range seed.Files {
		action, needed := file.Action()
		if !needed {
			continue
		}
		written, err := i.Seeds.Apply(ctx, file.Name)
		if err != nil {
			return result, fmt.Errorf("install %s: %w", seed.Name, err)
		}
		if written {
			result.Seed.Files[n].Applied = action
		}
	}
	return result, nil
}

func findSeed(seeds []ng.TrackerSeed, name string) (ng.TrackerSeed, error) {
	if seed, found := ng.FindSeed(seeds, name); found {
		return seed, nil
	}
	names := make([]string, 0, len(seeds))
	for _, seed := range seeds {
		names = append(names, seed.Name)
	}
	return ng.TrackerSeed{}, ng.NameError{What: "a tracker ng ships", Name: name, Valid: names}
}
