// Package checkout checks the checkouts of repos on this Mac below a folder, as ng check does.
package checkout

import (
	"context"
	"fmt"
	"path/filepath"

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

// Git reads where the clone at dir came from.
type Git interface {
	// Origin is empty when dir is not the top of a clone or a worktree with an origin.
	Origin(ctx context.Context, dir string) (origin string, occupied bool, err error)
}

// Check reports what is wrong across the checkouts below a folder: services whose copies differ, and prefixes two files define.
type Check struct {
	Tree     Tree
	Trackers Trackers
	Git      Git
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
	found := ng.CheckoutSnapshot{Files: tree, TrackerProblems: map[string]string{}, Origins: map[string]ng.Repo{}}
	for _, checkout := range tree.Checkouts {
		trackers, err := c.Trackers.RepoTrackerFiles(checkout.Repo, checkout.Files)
		if err != nil {
			found.TrackerProblems[checkout.Repo.Name] = err.Error()
			continue
		}
		if len(trackers) == 0 {
			continue
		}
		found.Trackers = append(found.Trackers, trackers...)
		if err := c.readOrigin(ctx, in.Root, checkout.Repo.Name, found.Origins); err != nil {
			return CheckResult{}, err
		}
	}
	return CheckResult{Checks: ng.CheckCheckouts(found)}, nil
}

// readOrigin notes the repo the checkout in the folder dir was cloned from, so two clones of one repo count as one.
// An origin ng cannot read as a repo, such as a path on this Mac, leaves the checkout a repo of its own.
func (c Check) readOrigin(ctx context.Context, root, dir string, origins map[string]ng.Repo) error {
	origin, _, err := c.Git.Origin(ctx, filepath.Join(root, dir))
	if err != nil {
		return fmt.Errorf("read where %s came from: %w", dir, err)
	}
	if repo, err := ng.ParseRepo(origin); err == nil {
		origins[dir] = repo
	}
	return nil
}
