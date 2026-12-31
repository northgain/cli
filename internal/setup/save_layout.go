package setup

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// SaveLayout keeps the sizes the user picked for the screen's panels, for the next ng to open with.
type SaveLayout struct {
	Layouts Layouts
}

// SaveLayoutInput is the sizes picked.
type SaveLayoutInput struct {
	Layout ng.ScreenLayout
}

// SaveLayoutResult says nothing: a save either happened or failed.
type SaveLayoutResult struct{}

// Run saves the sizes in place of those saved before.
func (s SaveLayout) Run(ctx context.Context, in SaveLayoutInput) (SaveLayoutResult, error) {
	if err := s.Layouts.SaveScreenLayout(ctx, in.Layout); err != nil {
		return SaveLayoutResult{}, err //nolint:wrapcheck // the adapter says what it was saving
	}
	return SaveLayoutResult{}, nil
}
