// Package servicetest holds fakes for the tests of the service use cases and their commands.
package servicetest

import (
	"context"
	"errors"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Dir is the folder the tests run ng in, the top of a clone of Monorepo.
const Dir = "/code/monorepo"

// Monorepo is the repo of the service the tests start.
func Monorepo() ng.Repo {
	return ngtest.Repo("https://github.com/northgain/monorepo")
}

// Postgres is the copy of a service the tests start, as a checkout defines it.
func Postgres() ng.ServiceCopy {
	return ng.ServiceCopy{
		Where:   "./apps/api/.ng/services/postgres-18",
		Service: ng.Service{Repo: Monorepo(), Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}},
		Script:  []byte("#!/bin/sh\n"),
	}
}

// Checkout is the folder ng runs in, a clone of Monorepo holding Copies, each in the folder its Where names:
// in that clone when it starts ./, and otherwise in the clone in its first folder. A copy's service.toml is written as its image and ports, as ngtest.ServiceSettings reads one, and read back as the service its folder names.
type Checkout struct {
	Copies []ng.ServiceCopy
	Err    error
	// Outside means the folder is in no clone.
	Outside bool
	// Origins is where each clone other than Dir came from, by its folder, or Dir too when it holds it.
	Origins map[string]string
	// GitErr is what git fails with, by the clone's folder.
	GitErr map[string]error
}

// CheckoutTop is Dir, or empty when the folder is Outside.
func (c Checkout) CheckoutTop(context.Context, string) (string, error) {
	if c.Outside {
		return "", nil
	}
	return Dir, nil
}

// CheckoutOrigin is the clone's origin, or its error in GitErr.
func (c Checkout) CheckoutOrigin(_ context.Context, dir string) (string, bool, error) {
	origin, ok := c.Origins[dir]
	if !ok && dir == Dir {
		origin = Monorepo().URL
	}
	return origin, true, c.GitErr[dir]
}

// NgFiles is the files of every copy, a service.toml and its ng-service when it has a script, or Err.
func (c Checkout) NgFiles(context.Context, string) (ng.CheckoutsFound, error) {
	files := map[string][]ng.RepoFile{}
	for _, copied := range c.Copies {
		dir, folder, _ := strings.Cut(copied.Where, "/")
		settings := []string{copied.Service.Image}
		for _, port := range copied.Service.Ports {
			settings = append(settings, strconv.Itoa(port))
		}
		files[dir] = append(files[dir], ng.RepoFile{Path: folder + "/" + ng.ServiceSettingsName, Data: []byte(strings.Join(settings, " "))})
		if copied.Script != nil {
			files[dir] = append(files[dir], ng.RepoFile{Path: folder + "/" + ng.ServiceScriptName, Data: copied.Script})
		}
	}
	var found ng.CheckoutsFound
	for _, dir := range slices.Sorted(maps.Keys(files)) {
		top := path.Join(Dir, dir)
		if dir == "." && c.Outside {
			top = ""
		}
		found.Checkouts = append(found.Checkouts, ng.CheckoutFiles{RepoFiles: ng.RepoFiles{Repo: ng.Repo{Name: dir}, Files: files[dir]}, Top: top})
	}
	return found, c.Err
}

// Service reads a service.toml NgFiles wrote.
func (Checkout) Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error) {
	return ngtest.ServiceSettings(repo, file) //nolint:wrapcheck // a fake stands in for the reader, whose errors name the file
}

// Locks is the services' locks.
type Locks struct {
	// Held is the name of the service another ng holds.
	Held string
	// Waited is whether each take would wait, in order.
	Waited   []bool
	Released int
	// OnTake runs as a lock is taken, for what another ng changes while a run waits to take it.
	OnTake func()
}

// TakeService takes the lock unless it is Held and the take would not wait.
func (l *Locks) TakeService(_ context.Context, service ng.Service, wait bool) (io.Closer, bool, error) {
	l.Waited = append(l.Waited, wait)
	if service.Name == l.Held && !wait {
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
	// Others are other services' containers, as Held makes one.
	Others []ng.AgentContainer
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

// ServiceContainers lists the container and Others, leaving out those of another name.
func (d *Docker) ServiceContainers(_ context.Context, name string) ([]ng.AgentContainer, error) {
	all := slices.Clone(d.Others)
	if d.State != ng.ContainerMissing {
		all = append(all, ng.AgentContainer{Labels: maps.Clone(d.Labels), State: d.State})
	}
	return slices.DeleteFunc(all, func(c ng.AgentContainer) bool {
		service, ok := ng.ServiceFromLabels(c.Labels)
		return !ok || service.Name != name
	}), nil
}

// other is the one of Others named container, or nil.
func (d *Docker) other(container string) *ng.AgentContainer {
	at := slices.IndexFunc(d.Others, func(c ng.AgentContainer) bool { return c.Name == container })
	if at < 0 {
		return nil
	}
	return &d.Others[at]
}

// FindService reports the one of Others with the service's container name, or else State and Labels.
func (d *Docker) FindService(_ context.Context, service ng.Service) (ng.ContainerState, map[string]string, error) {
	if other := d.other(service.Container()); other != nil {
		return other.State, maps.Clone(other.Labels), nil
	}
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

// StopContainer stops the container, or the one of Others with the name.
func (d *Docker) StopContainer(_ context.Context, container string) error {
	if other := d.other(container); other != nil {
		other.State = ng.ContainerStopped
		return d.call("stop-container")
	}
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

// ServiceUsers is each of Users labelled as using the service.
func (d *Docker) ServiceUsers(_ context.Context, service ng.Service) ([]ng.AgentContainer, error) {
	return slices.DeleteFunc(slices.Clone(d.Users), func(c ng.AgentContainer) bool {
		for label, value := range service.UsersSelector() {
			if c.Labels[label] != value {
				return true
			}
		}
		return false
	}), nil
}

// Held is a service's container, running.
func Held(service ng.Service) ng.AgentContainer {
	return ng.AgentContainer{Name: service.Container(), Labels: service.Labels(), State: ng.ContainerRunning}
}

// User is the running container of a worker on target that uses the service Postgres describes.
func User(target string) ng.AgentContainer {
	return UserOf(Postgres().Service, target)
}

// UserOf is the running container of a worker on target that uses service.
func UserOf(service ng.Service, target string) ng.AgentContainer {
	agent := ng.Agent{Target: target, Kind: ng.WorkerKind, Harness: "fake", Model: "small"}
	labels := agent.Labels()
	maps.Copy(labels, service.UsersSelector())
	return ng.AgentContainer{Name: agent.Container(), Labels: labels, State: ng.ContainerRunning}
}
