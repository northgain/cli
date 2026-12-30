package config

import (
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// serviceSettings is a service.toml: the stock image a service runs, and the ports agents reach it on.
type serviceSettings struct {
	Image string `toml:"image"`
	Ports []int  `toml:"ports"`
}

// Service reads a service's service.toml from repo strictly, the service named by its folder, and refuses a service ng cannot use.
func (Files) Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error) {
	source := repo.FileWhere(file.Path)
	name, ok := ng.ServiceOf(file.Path)
	if !ok {
		return ng.Service{}, fmt.Errorf("%s: is not a service's %s", source, ng.ServiceSettingsName)
	}
	var typed serviceSettings
	if err := decodeStrict(source, file.Data, &typed); err != nil {
		return ng.Service{}, err
	}
	service := ng.Service{Name: name, Image: typed.Image, Ports: typed.Ports}
	if err := service.Check(); err != nil {
		return ng.Service{}, fmt.Errorf("%s: %w", source, err)
	}
	return service, nil
}
