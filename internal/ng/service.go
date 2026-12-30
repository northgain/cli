package ng

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ServiceSettingsName is the file in a service's folder that names its image and ports.
const ServiceSettingsName = "service.toml"

const (
	maxServiceName = 40
	maxImage       = 255
	maxPort        = 65535
)

var (
	serviceName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*-[0-9]+$`)
	// imageReference is Docker's [host[:port]/]path[:tag][@digest], starting with a letter or digit so it never reads as an option.
	imageReference = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(:[0-9]+)?(/[a-z0-9][a-z0-9._-]*)*(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(@sha256:[0-9a-f]{64})?$`)
)

// CheckServiceName refuses a service's name, read from its folder, that cannot name its container and volume.
func CheckServiceName(name string) error {
	if len(name) > maxServiceName || !serviceName.MatchString(name) {
		return fmt.Errorf("service %q must be lowercase words joined by dashes, ending in its version, such as postgres-18, and at most %d characters",
			name, maxServiceName)
	}
	return nil
}

// Service is one shared service, as its folder and its service.toml describe it.
type Service struct {
	// Name is its folder's, and carries its version, such as postgres-18.
	Name string
	// Image is the stock image its container runs, such as postgres:18-alpine.
	Image string
	// Ports are the ones an agent's firewall lets it reach the service on.
	Ports []int
}

// Check refuses a service whose name, image or ports ng cannot use.
func (s Service) Check() error {
	if err := CheckServiceName(s.Name); err != nil {
		return err
	}
	switch {
	case s.Image == "":
		return errors.New("has no image")
	case len(s.Image) > maxImage || !imageReference.MatchString(s.Image):
		return fmt.Errorf("image %q is not an image's name, such as postgres:18-alpine", s.Image)
	case len(s.Ports) == 0:
		return errors.New("has no ports")
	}
	for i, port := range s.Ports {
		switch {
		case port < 1 || port > maxPort:
			return fmt.Errorf("port %d is not from 1 to %d", port, maxPort)
		case slices.Contains(s.Ports[:i], port):
			return fmt.Errorf("lists port %d twice", port)
		}
	}
	return nil
}

// ServiceValues are named values a service gave one agent, plain or secret. No name is in both.
type ServiceValues struct {
	Plain  map[string]string
	Secret map[string]Secret
}

type serviceReply struct {
	Values *map[string]string `json:"values"`
	Secret *[]string          `json:"secret"`
}

// ParseServiceReply reads what a service's add-agent printed: its values, and which of them hold a password.
func ParseServiceReply(reply []byte) (ServiceValues, error) {
	decoder := json.NewDecoder(bytes.NewReader(reply))
	decoder.DisallowUnknownFields()
	var got serviceReply
	if err := decoder.Decode(&got); err != nil {
		return ServiceValues{}, fmt.Errorf("is not one JSON object: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return ServiceValues{}, errors.New("holds more than one JSON object")
	}
	switch {
	case got.Values == nil:
		return ServiceValues{}, errors.New("has no values")
	case got.Secret == nil:
		return ServiceValues{}, errors.New("has no secret")
	}
	values := ServiceValues{Plain: map[string]string{}, Secret: map[string]Secret{}}
	for _, name := range *got.Secret {
		if _, ok := (*got.Values)[name]; !ok {
			return ServiceValues{}, fmt.Errorf("secret names %q, which values does not hold", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(*got.Values)) {
		value := (*got.Values)[name]
		switch {
		case strings.Contains(value, "\x00"):
			return ServiceValues{}, fmt.Errorf("value %q holds a NUL character, which no variable can", name)
		case slices.Contains(*got.Secret, name):
			values.Secret[name] = NewSecret(value)
		default:
			values.Plain[name] = value
		}
	}
	return values, nil
}

// Env names each value an app maps, by the variable it maps it to in its [services.<service>] table. A value it does not map is left out.
func (v ServiceValues) Env(service string, variables map[string]string) (ServiceValues, error) {
	env := ServiceValues{Plain: map[string]string{}, Secret: map[string]Secret{}}
	mappedTo := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(variables)) {
		variable := variables[name]
		if !IsEnvName(variable) {
			return ServiceValues{}, fmt.Errorf("[services.%s] maps %q to %q, which is not a variable's name", service, name, variable)
		}
		if other, taken := mappedTo[variable]; taken {
			return ServiceValues{}, fmt.Errorf("[services.%s] maps both %q and %q to %s", service, other, name, variable)
		}
		mappedTo[variable] = name
		if plain, ok := v.Plain[name]; ok {
			env.Plain[variable] = plain
		} else if secret, ok := v.Secret[name]; ok {
			env.Secret[variable] = secret
		} else {
			return ServiceValues{}, fmt.Errorf("[services.%s] maps %q, which %s did not print; it printed %s", service, name, service, v.names())
		}
	}
	return env, nil
}

// names lists every value's name, quoted, since a service picks them.
func (v ServiceValues) names() string {
	names := slices.Concat(slices.Collect(maps.Keys(v.Plain)), slices.Collect(maps.Keys(v.Secret)))
	slices.Sort(names)
	if len(names) == 0 {
		return "none"
	}
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = strconv.Quote(name)
	}
	return strings.Join(quoted, ", ")
}
