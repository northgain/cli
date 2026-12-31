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

// Services reads a service.toml strictly, refusing a service ng cannot use, as ng service start reads it.
type Services interface {
	Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error)
}

// Git reads where the checkout at dir was cloned from.
type Git interface {
	// CheckoutOrigin is empty when dir is not the top of a clone or a worktree with an origin.
	CheckoutOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error)
}

// Check reports what is wrong across the checkouts below a folder: services whose copies differ, and prefixes two files define.
type Check struct {
	Tree     Tree
	Services Services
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
	found := ng.CheckoutSnapshot{Unread: tree.Unread}
	for _, files := range tree.Checkouts {
		// A cancelled run is no problem with a checkout, so it ends the run rather than becoming a warning.
		if err := ctx.Err(); err != nil {
			return CheckResult{}, fmt.Errorf("check the checkouts: %w", err)
		}
		found.Checkouts = append(found.Checkouts, c.checkout(ctx, in.Root, files))
	}
	// A git run the cancel cut short looks like a checkout git could not place.
	if err := ctx.Err(); err != nil {
		return CheckResult{}, fmt.Errorf("check the checkouts: %w", err)
	}
	return CheckResult{Checks: ng.CheckCheckouts(found)}, nil
}

// checkout reads a checkout's services and tracker files, and for a clone that holds any, the repo it was cloned from, so two clones of one repo count as one.
func (c Check) checkout(ctx context.Context, root string, files ng.CheckoutFiles) ng.CheckoutChecked {
	checked := ng.CheckoutChecked{CheckoutFiles: files, Services: c.services(files.RepoFiles)}
	trackers, err := c.Trackers.RepoTrackerFiles(files.Repo, files.Files)
	if err != nil {
		checked.TrackerProblem = err.Error()
		return checked
	}
	checked.Trackers = trackers
	// A folder that holds no .git, such as a folder of repos ng check runs in, is no clone, so git has nothing to say of it.
	if len(trackers) == 0 || !files.Clone {
		return checked
	}
	origin, _, err := c.Git.CheckoutOrigin(ctx, filepath.Join(root, files.Repo.Name))
	if err != nil {
		checked.OriginProblem = err.Error()
		return checked
	}
	// An origin that names no repo, such as a path on this Mac, leaves the checkout a repo of its own.
	if repo, err := ng.ParseRepo(ng.WithoutCredentials(origin)); err == nil {
		checked.Origin = &repo
	}
	return checked
}

// services reads each copy of a service in a checkout the way ng service start does, so ng check compares what it would.
func (c Check) services(files ng.RepoFiles) []ng.ServiceRead {
	var reads []ng.ServiceRead
	for _, folder := range ng.ServiceFoldersIn(files.Files) {
		where := files.Repo.FileWhere(folder.Path)
		read := ng.ServiceRead{Name: folder.Name, Copy: ng.ServiceCopy{Where: where}}
		service, err := c.Services.Service(files.Repo, folder.Settings)
		switch {
		case err != nil:
			read.Problem = err.Error()
		case folder.Script == nil:
			read.Problem = where + ": holds no " + ng.ServiceScriptName + " ng could read"
		default:
			read.Copy.Service, read.Copy.Script = service, folder.Script.Data
		}
		reads = append(reads, read)
	}
	return reads
}
