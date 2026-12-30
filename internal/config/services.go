package config

import (
	"fmt"
	"reflect"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

// serviceSettings is a service.toml: the stock image a service runs, and the ports agents reach it on.
type serviceSettings struct {
	Image string `toml:"image"`
	Ports []int  `toml:"ports"`
}

// Service reads the service.toml of the service whose folder is name, strictly, from source, and refuses a service ng cannot use.
func (Files) Service(name, source string, data []byte) (ng.Service, error) {
	var typed serviceSettings
	meta, err := decodeSmall(source, data, &typed)
	if err != nil {
		return ng.Service{}, err
	}
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[serviceSettings]())
	if err := checkKeys(source, meta.Keys(), known, toml.Key.String); err != nil {
		return ng.Service{}, err
	}
	service := ng.Service{Name: name, Image: typed.Image, Ports: typed.Ports}
	if err := service.Check(); err != nil {
		return ng.Service{}, fmt.Errorf("%s: %w", source, err)
	}
	return service, nil
}
