package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/northgain/cli/internal/ng"
)

// mostScript is far more than any ng-service needs, so a folder that holds something else is not read whole.
const mostScript = 64 << 10

// serviceSettings is a service.toml: the stock image a service runs, and the ports agents reach it on.
type serviceSettings struct {
	Image string `toml:"image"`
	Ports []int  `toml:"ports"`
}

// Service reads a service's service.toml from repo strictly, the service named by its folder, and refuses a service ng cannot use.
func (Files) Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error) {
	return readService(repo.FileWhere(file.Path), file.Path, file.Data)
}

// readService reads the service.toml at file, which source names to the user.
func readService(source, file string, data []byte) (ng.Service, error) {
	name, ok := ng.ServiceOf(file)
	if !ok {
		return ng.Service{}, fmt.Errorf("%s: is not a service's %s", source, ng.ServiceSettingsName)
	}
	typed, err := decodeStrict[serviceSettings](source, data)
	if err != nil {
		return ng.Service{}, err
	}
	service := ng.Service{Name: name, Image: typed.Image, Ports: typed.Ports}
	if err := service.Check(); err != nil {
		return ng.Service{}, fmt.Errorf("%s: %w", source, err)
	}
	return service, nil
}

// ServiceCopies reads the folders of the service named name in dir and below it, each named by its path from dir:
// its service.toml and its ng-service. names is every service defined there, read from where each service.toml sits, so a broken
// folder of another service stops nothing, nor does a folder it cannot read. Git's folder and node_modules are never looked in,
// since they hold no app's .ng and can be large.
// A link is refused.
func (Files) ServiceCopies(ctx context.Context, dir, name string) (copies []ng.ServiceCopy, names []string, err error) {
	err = fs.WalkDir(os.DirFS(dir), ".", func(file string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil && file != "." && entry != nil && entry.IsDir() && !holdsService(file, name):
			return fs.SkipDir
		case err != nil:
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		case entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules"):
			return fs.SkipDir
		}
		found, ok := ng.ServiceOf(file)
		if !ok || entry.IsDir() {
			return nil
		}
		if ng.CheckServiceName(found) == nil && !slices.Contains(names, found) {
			names = append(names, found)
		}
		if found != name {
			return nil
		}
		source, folder := ng.Printable(file), ng.Printable(path.Dir(file))
		toml, err := readPlain(dir, file, maxSmallTOML)
		if err != nil {
			return err
		}
		service, err := readService(source, file, toml)
		if err != nil {
			return err
		}
		script, err := readPlain(dir, path.Join(path.Dir(file), ng.ServiceScriptName), mostScript)
		if err != nil {
			return err
		}
		copies = append(copies, ng.ServiceCopy{Where: folder, Service: service, Script: script})
		return nil
	})
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("read the services in %s: %w", dir, ctx.Err())
	// A path in a repo may hold anything, and the error names one.
	case err != nil:
		return nil, nil, fmt.Errorf("read the services in %s: %s", ng.Printable(dir), ng.Printable(err.Error())) //nolint:err113 // the error is shown, never checked
	}
	slices.Sort(names)
	return copies, names, nil
}

// holdsService reports whether folder is the named service's own.
func holdsService(folder, name string) bool {
	found, ok := ng.ServiceOf(path.Join(folder, ng.ServiceSettingsName))
	return ok && found == name
}

// readPlain reads the file at name in dir, refusing a link, anything that is not a file, and a file larger than most.
// It opens no link and never waits on a pipe, so what it checks is what it reads.
func readPlain(dir, name string, most int64) ([]byte, error) {
	full := filepath.Join(dir, filepath.FromSlash(name))
	file, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, syscall.ELOOP):
		return nil, ng.NotAFile(full) //nolint:wrapcheck // it names the file and says why
	case err != nil:
		return nil, err //nolint:wrapcheck // the error names the file
	}
	defer file.Close() //nolint:errcheck // only read
	info, err := file.Stat()
	switch {
	case err != nil:
		return nil, err //nolint:wrapcheck // the error names the file
	case !info.Mode().IsRegular():
		return nil, ng.NotAFile(full) //nolint:wrapcheck // it names the file and says why
	}
	data, err := io.ReadAll(io.LimitReader(file, most+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s: %w", name, err)
	case int64(len(data)) > most:
		return nil, fmt.Errorf("%s: larger than %d bytes", name, most)
	}
	return data, nil
}
