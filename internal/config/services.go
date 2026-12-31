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

// appSettings is an app.toml: the services an app uses, and the variable each value it needs goes in.
type appSettings struct {
	Services ng.ServiceMappings `toml:"services"`
}

// AppServices reads the services an app uses from its app.toml in repo strictly, and refuses a mapping ng cannot use.
func (Files) AppServices(repo ng.Repo, file ng.RepoFile) (ng.ServiceMappings, error) {
	source := repo.FileWhere(file.Path)
	typed, err := decodeStrict[appSettings](source, file.Data)
	if err != nil {
		return nil, err
	}
	if err := typed.Services.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return typed.Services, nil
}
