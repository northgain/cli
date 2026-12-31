// Package checkouttest holds fakes of the folders below where ng check runs, and of reading their tracker files, for tests of the checkout use cases and of the commands that run them.
package checkouttest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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

// Checkout is the files of the clone in the folder named dir.
func Checkout(dir string, files ...ng.RepoFile) ng.CheckoutFiles {
	return ng.CheckoutFiles{RepoFiles: ng.RepoFiles{Repo: ng.Repo{Name: dir}, Files: files}, Clone: true}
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

// Settings reads a service.toml written as its image and ports, as servicetest.Checkout writes one, as the service its folder names, or fails with Problems, by the file's path.
type Settings struct {
	Problems map[string]error
}

// Service hands back the service, or its problem.
func (s Settings) Service(_ ng.Repo, file ng.RepoFile) (ng.Service, error) {
	if err := s.Problems[file.Path]; err != nil {
		return ng.Service{}, err
	}
	name, _ := ng.ServiceOf(file.Path) // ng hands it only a service.toml
	settings := strings.Fields(string(file.Data))
	if len(settings) == 0 {
		return ng.Service{}, errors.New(file.Path + ": names no image")
	}
	service := ng.Service{Name: name, Image: settings[0]}
	for _, port := range settings[1:] {
		p, err := strconv.Atoi(port)
		if err != nil {
			return ng.Service{}, fmt.Errorf("port %q: %w", port, err)
		}
		service.Ports = append(service.Ports, p)
	}
	return service, nil
}
