// Package servicetest holds fakes for the tests of the service use cases and their commands.
package servicetest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Postgres is the copy of a service the tests start, as a checkout defines it.
func Postgres() ng.ServiceCopy {
	return ng.ServiceCopy{
		Where:   "./apps/api/.ng/services/postgres-18",
		Service: ng.Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}},
		Script:  []byte("#!/bin/sh\n"),
	}
}

// Checkout is the folder ng runs in, holding Copies, each in the folder its Where names.
// A copy's service.toml is written as its image and ports, as checkouttest.Settings reads one, and read back as the service its folder names.
type Checkout struct {
	Copies []ng.ServiceCopy
	Err    error
}

// NgFiles is the files of every copy, a service.toml and its ng-service when it has a script, or Err.
func (c Checkout) NgFiles(context.Context, string) (ng.CheckoutsFound, error) {
	var files []ng.RepoFile
	for _, copied := range c.Copies {
		folder := strings.TrimPrefix(copied.Where, "./")
		settings := []string{copied.Service.Image}
		for _, port := range copied.Service.Ports {
			settings = append(settings, strconv.Itoa(port))
		}
		files = append(files, ng.RepoFile{Path: folder + "/" + ng.ServiceSettingsName, Data: []byte(strings.Join(settings, " "))})
		if copied.Script != nil {
			files = append(files, ng.RepoFile{Path: folder + "/" + ng.ServiceScriptName, Data: copied.Script})
		}
	}
	return ng.CheckoutsFound{Checkouts: []ng.CheckoutFiles{{RepoFiles: ng.RepoFiles{Repo: ng.Repo{Name: "."}, Files: files}}}}, c.Err
}

// Service reads a service.toml NgFiles wrote.
func (Checkout) Service(_ ng.Repo, file ng.RepoFile) (ng.Service, error) {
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

// Locks is the services' locks.
type Locks struct {
	// Held is the service another ng holds.
	Held string
	// Waited is whether each take would wait, in order.
	Waited   []bool
	Released int
	// OnTake runs as a lock is taken, for what another ng changes while a run waits to take it.
	OnTake func()
}

// TakeService takes the lock unless it is Held and the take would not wait.
func (l *Locks) TakeService(_ context.Context, name string, wait bool) (io.Closer, bool, error) {
	l.Waited = append(l.Waited, wait)
	if name == l.Held && !wait {
		return nil, false, nil
	}
	if l.OnTake != nil {
		l.OnTake()
	}
	return ngtest.Closer(func() { l.Released++ }), true, nil
}

// Docker is Docker as the service use cases see it: one network, one service's container and its users.
// Each call that changes something is recorded in Calls.
type Docker struct {
	Network bool
	State   ng.ContainerState
	Labels  map[string]string
	// Declared is the paths the image keeps its data in, and Pulls counts the reads of them.
	Declared []string
	Pulls    int
	// NotReady is how many asks answer not ready before one answers ready.
	NotReady int
	// States is the state each ask finds the container in, in turn; past its end the container stays as it was.
	States []ng.ContainerState
	Asks   int
	Users  []ng.AgentContainer
	Script []byte
	Calls  []string
	// FailOn names a call that fails, as Calls records it.
	FailOn string
	// FailWith is what the call FailOn names fails with, and its name and "failed" when empty.
	FailWith string
}

// Running is Docker holding service's container, running, made from what its service.toml says now.
func Running(service ng.Service) *Docker {
	return &Docker{Network: true, State: ng.ContainerRunning, Labels: service.Labels(), Declared: []string{"/var/lib/postgresql"}}
}

func (d *Docker) call(name string) error {
	d.Calls = append(d.Calls, name)
	if name == d.FailOn && d.FailWith != "" {
		return errors.New(d.FailWith)
	}
	if name == d.FailOn {
		return errors.New(name + " failed")
	}
	return nil
}

// NetworkExists reports Network.
func (d *Docker) NetworkExists(context.Context, string) (bool, error) {
	return d.Network, nil
}

// CreateNetwork makes the network.
func (d *Docker) CreateNetwork(context.Context, string) error {
	d.Network = true
	return d.call("create-network")
}

// ImageVolumes is Declared.
func (d *Docker) ImageVolumes(context.Context, string) ([]string, error) {
	d.Pulls++
	return d.Declared, nil
}

// CreateServiceVolume makes the volume of path.
func (d *Docker) CreateServiceVolume(_ context.Context, _ ng.Service, path string) error {
	return d.call("create-volume " + path)
}

// FindService reports State and Labels.
func (d *Docker) FindService(context.Context, string) (ng.ContainerState, map[string]string, error) {
	return d.State, maps.Clone(d.Labels), nil
}

// CreateServiceContainer makes the container, stopped.
func (d *Docker) CreateServiceContainer(_ context.Context, spec ng.ServiceSpec) error {
	d.State, d.Labels = ng.ContainerStopped, spec.Service.Labels()
	return d.call("create-container " + spec.Service.Image)
}

// StartContainer starts the container.
func (d *Docker) StartContainer(context.Context, string) error {
	d.State = ng.ContainerRunning
	return d.call("start-container")
}

// StopContainer stops the container.
func (d *Docker) StopContainer(context.Context, string) error {
	d.State = ng.ContainerStopped
	return d.call("stop-container")
}

// RemoveContainer removes the container, and keeps its volumes.
func (d *Docker) RemoveContainer(context.Context, string) error {
	d.State, d.Labels = ng.ContainerMissing, nil
	return d.call("remove-container")
}

// CopyScript keeps script.
func (d *Docker) CopyScript(_ context.Context, _ string, script []byte) error {
	d.Script = slices.Clone(script)
	return d.call("copy-script")
}

// ServiceReady moves the container to its next state in States, then answers not ready NotReady times, then ready while it runs.
func (d *Docker) ServiceReady(context.Context, string) (bool, error) {
	if d.Asks < len(d.States) {
		d.State = d.States[d.Asks]
	}
	d.Asks++
	return d.State == ng.ContainerRunning && d.Asks > d.NotReady, nil
}

// ServiceUsers is Users.
func (d *Docker) ServiceUsers(context.Context, string) ([]ng.AgentContainer, error) {
	return d.Users, nil
}

// User is the running container of a worker on target that uses the service named service.
func User(target, service string) ng.AgentContainer {
	agent := ng.Agent{Target: target, Kind: ng.WorkerKind, Harness: "fake", Model: "small"}
	labels := agent.Labels()
	maps.Copy(labels, ng.ServiceUsersSelector(service))
	return ng.AgentContainer{Name: agent.Container(), Labels: labels, State: ng.ContainerRunning}
}
