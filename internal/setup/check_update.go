package setup

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// CheckUpdate finds whether a release of ng newer than the one that runs is out. It changes nothing.
type CheckUpdate struct {
	Releases Releases
}

// CheckUpdateInput is the version of the ng that runs.
type CheckUpdateInput struct {
	Version string
}

// CheckUpdateResult is the newest release, and whether it is newer than the ng that runs.
type CheckUpdateResult struct {
	Newest ng.Version
	Newer  bool
	// Diagnostics is why ng cannot tell: a build that is no release, or a latest tag that is no version.
	Diagnostics []ng.Diagnostic
}

// Run asks for the latest release, unless the ng that runs is no release, and compares the two.
func (c CheckUpdate) Run(ctx context.Context, in CheckUpdateInput) (CheckUpdateResult, error) {
	running, refused := ng.RunningRelease(in.Version)
	if refused != nil {
		return CheckUpdateResult{Diagnostics: []ng.Diagnostic{*refused}}, nil
	}
	latest, err := c.Releases.Latest(ctx)
	if err != nil {
		return CheckUpdateResult{}, fmt.Errorf("find the latest release: %w", err)
	}
	newest, newer, refused := ng.PlanUpdate(running, latest)
	if refused != nil {
		return CheckUpdateResult{Diagnostics: []ng.Diagnostic{*refused}}, nil
	}
	return CheckUpdateResult{Newest: newest, Newer: newer}, nil
}
