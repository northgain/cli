// Package checkouttest holds fakes of the folders below where ng check runs, and of reading their tracker files, for tests of the checkout use cases and of the commands that run them.
package checkouttest

import (
	"context"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Tree is the folders below where ng check runs, as Found says. Reads counts the walks.
type Tree struct {
	Found ng.CheckoutsFound
	Err   error
	Reads int
}

// NgFiles hands back Found, or Err.
func (t *Tree) NgFiles(context.Context, string) (ng.CheckoutsFound, error) {
	t.Reads++
	return t.Found, t.Err
}

// Trackers reads a tracker file's prefix as its whole text, and refuses every file of a checkout named in Problems with its error.
type Trackers struct {
	Problems map[string]error
}

// RepoTrackerFiles picks out the tracker files, each with its text as its prefix.
func (t Trackers) RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error) {
	if err := t.Problems[repo.Name]; err != nil {
		return nil, err
	}
	found := ng.TrackerFilesIn(repo, files)
	for i := range found {
		found[i].Prefix = strings.TrimSpace(string(found[i].Settings))
	}
	return found, nil
}

// File is a file of a checkout, whose text is data.
func File(path, data string) ng.RepoFile {
	return ng.RepoFile{Path: path, Data: []byte(data)}
}

// Checkout is the files of the checkout in the folder named dir.
func Checkout(dir string, files ...ng.RepoFile) ng.RepoFiles {
	return ng.RepoFiles{Repo: ng.Repo{Name: dir}, Files: files}
}
