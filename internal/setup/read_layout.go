package setup

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Layouts is where the sizes the user picked for the screen's panels are kept between runs.
type Layouts interface {
	// ScreenLayout is no sizes when none were saved, or what was saved cannot be read as sizes.
	ScreenLayout(ctx context.Context) (ng.ScreenLayout, error)
	SaveScreenLayout(ctx context.Context, layout ng.ScreenLayout) error
}

// ReadLayout reads the sizes the user last picked for the screen's panels. It changes nothing.
type ReadLayout struct {
	Layouts Layouts
}

// ReadLayoutInput asks for nothing.
type ReadLayoutInput struct{}

// ReadLayoutResult is the sizes last saved, each zero where ng's own size is wanted.
type ReadLayoutResult struct {
	Layout ng.ScreenLayout
}

// Run reads the saved sizes.
func (r ReadLayout) Run(ctx context.Context, _ ReadLayoutInput) (ReadLayoutResult, error) {
	layout, err := r.Layouts.ScreenLayout(ctx)
	if err != nil {
		return ReadLayoutResult{}, err //nolint:wrapcheck // the adapter says what it was reading
	}
	return ReadLayoutResult{Layout: layout}, nil
}
