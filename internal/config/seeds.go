package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// TrackerSeeds reports each tracker ng ships, in order, and how each of its files stands in the trackers folder on this Mac.
// A file ng cannot use is reported with its problem, and is not an error.
func (f Files) TrackerSeeds(ctx context.Context) ([]ng.TrackerSeed, error) {
	files, err := f.findShipped(ctx, ng.TrackersDir)
	if err != nil {
		return nil, fmt.Errorf("find tracker seeds: %w", err)
	}
	var seeds []ng.TrackerSeed
	for _, file := range files {
		name, _, _ := strings.Cut(file.Name, "/")
		if len(seeds) == 0 || seeds[len(seeds)-1].Name != name {
			seeds = append(seeds, ng.TrackerSeed{Name: name})
		}
		seeds[len(seeds)-1].Files = append(seeds[len(seeds)-1].Files, file)
	}
	return seeds, nil
}

// WriteSeedFile brings one file of a tracker seed, named from the trackers folder, to the text ng ships.
// It writes a missing one and replaces one an older ng wrote, and reports false, changing nothing, for any other.
func (f Files) WriteSeedFile(ctx context.Context, name string) (written bool, err error) {
	return f.writeShipped(ctx, ng.TrackersDir, name)
}
