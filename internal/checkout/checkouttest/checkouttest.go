// Package checkouttest holds fakes of the folders below where ng check runs, and of reading their tracker files, for tests of the checkout use cases and of the commands that run them.
package checkouttest

import (
	"context"
	"path"
	"strings"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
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
func File(at, data string) ng.RepoFile {
	return ng.RepoFile{Path: at, Data: []byte(data)}
}

// Root is the folder the tests run ng check in.
const Root = "/home/dev/src"

// Checkout is the files of the clone in the folder of Root named dir.
func Checkout(dir string, files ...ng.RepoFile) ng.CheckoutFiles {
	return ng.CheckoutFiles{RepoFiles: ng.RepoFiles{Repo: ng.Repo{Name: dir}, Files: files}, Top: path.Join(Root, dir)}
}

// Git answers where each clone came from by Origins, keyed by the clone's folder, and with no origin for any other. Asked lists each folder asked about.
type Git struct {
	Origins map[string]string
	Err     error
	Asked   []string
}

// CheckoutOrigin hands back the folder's origin, or Err.
func (g *Git) CheckoutOrigin(_ context.Context, dir string) (string, bool, error) {
	g.Asked = append(g.Asked, dir)
	return g.Origins[dir], true, g.Err
}

// Settings reads a service.toml as ngtest.ServiceSettings does, or fails with Problems, by the file's path.
type Settings struct {
	Problems map[string]error
}

// Service hands back the service, or its problem.
func (s Settings) Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error) {
	if err := s.Problems[file.Path]; err != nil {
		return ng.Service{}, err
	}
	return ngtest.ServiceSettings(repo, file) //nolint:wrapcheck // a fake stands in for the reader, whose errors name the file
}
