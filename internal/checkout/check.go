// Package checkout checks the checkouts of repos on this Mac below a folder, as ng check does.
package checkout

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Tree is the folders on this Mac below root.
type Tree interface {
	// NgFiles reads every file of every .ng folder below root, by the checkout it is in, and lists each place it could not read.
	NgFiles(ctx context.Context, root string) (ng.CheckoutsFound, error)
}

// Trackers reads the prefix of each tracker file among files read from repo.
type Trackers interface {
	RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error)
}

// Check reports what is wrong across the checkouts below a folder: services whose copies differ, and prefixes two files define.
type Check struct {
	Tree     Tree
	Trackers Trackers
}

// CheckInput is the folder ng check runs in.
type CheckInput struct {
	Root string
}

// CheckResult is the checklist, a line for each service and each prefix, and a warning for each place ng could not read.
type CheckResult struct {
	Checks []ng.Check
}

// Run reads every .ng below the folder once, then checks what it read.
func (c Check) Run(ctx context.Context, in CheckInput) (CheckResult, error) {
	tree, err := c.Tree.NgFiles(ctx, in.Root)
	if err != nil {
		return CheckResult{}, fmt.Errorf("read the .ng folders: %w", err)
	}
	found := ng.CheckoutSnapshot{Files: tree, TrackerProblems: map[string]string{}}
	for _, checkout := range tree.Checkouts {
		trackers, err := c.Trackers.RepoTrackerFiles(checkout.Repo, checkout.Files)
		if err != nil {
			found.TrackerProblems[checkout.Repo.Name] = err.Error()
			continue
		}
		found.Trackers = append(found.Trackers, trackers...)
	}
	return CheckResult{Checks: ng.CheckCheckouts(found)}, nil
}
