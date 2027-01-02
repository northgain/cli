package config

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// sightingsFolder is where each hub's runner keeps how it saw agents stand, for the runner after it.
const sightingsFolder = "seen"

// Sightings is how hub's runner last saved that it saw agents stand, and none when there is no file or it is not one ng wrote.
func (s State) Sightings(ctx context.Context, hub string) ([]ng.Sighting, error) {
	sightings, err := readOfHub[[]ng.Sighting](ctx, s, sightingsFolder, hub)
	if err != nil {
		return nil, fmt.Errorf("read how agents stood: %w", err)
	}
	return sightings, nil
}

// SaveSightings writes the sightings in place of those before, private to its user.
func (s State) SaveSightings(ctx context.Context, hub string, sightings []ng.Sighting) error {
	err := s.saveOfHub(ctx, sightingsFolder, hub, sightings)
	if err != nil {
		return fmt.Errorf("save how agents stood: %w", err)
	}
	return nil
}
