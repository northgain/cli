package ng

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// ServiceScriptName is the script in a service's folder that answers ng's commands, which a start copies into its container.
const ServiceScriptName = "ng-service"

const (
	servicePrefix = "ng-service-"

	labelService         = "ng.service"
	labelServiceSettings = "ng.service-settings"
	labelVolumePath      = "ng.volume-path"
	// labelUses, then a service's name, marks an agent's container as using that service.
	labelUses = "ng.uses."
	used      = "1"

	// pathHash is how many hex digits of a path's hash name its volume: enough that two paths of one image never share one.
	pathHash = 8
	// settingsHash is how many hex digits of a service's image and ports its container's label keeps.
	settingsHash = 16
)

// Container is the name of the service's one container, which every agent shares.
func (s Service) Container() string {
	return servicePrefix + s.Name
}

// Volume names the volume the service keeps the data of path in, one of the paths its image declares.
// It is named by the path, not its place in the image's list, so a new image that adds a path moves no data.
func (s Service) Volume(path string) string {
	sum := sha256.Sum256([]byte(path))
	return s.Container() + "-" + hex.EncodeToString(sum[:])[:pathHash]
}

// Labels are what the service's container carries. The settings label changes with its image and ports, so a changed service.toml is seen.
func (s Service) Labels() map[string]string {
	labels := ServiceSelector(s.Name)
	labels[labelServiceSettings] = s.settings()
	return labels
}

// VolumeLabels are what the volume of path carries.
func (s Service) VolumeLabels(path string) map[string]string {
	labels := ServiceSelector(s.Name)
	labels[labelVolumePath] = path
	return labels
}

// ServiceSelector finds what ng made for the service named name: its container and its volumes.
func ServiceSelector(name string) map[string]string {
	return map[string]string{labelOwned: owned, labelService: name}
}

// ServiceUsersSelector finds the containers of agents that use the service named name.
func ServiceUsersSelector(name string) map[string]string {
	return map[string]string{labelOwned: owned, labelUses + name: used}
}

// settings stands for everything service.toml says of the service, so two that differ in any of it differ here.
func (s Service) settings() string {
	ports := make([]string, len(s.Ports))
	for i, port := range s.Ports {
		ports[i] = strconv.Itoa(port)
	}
	sum := sha256.Sum256([]byte(s.Image + "\n" + strings.Join(ports, ",")))
	return hex.EncodeToString(sum[:])[:settingsHash]
}

// StopCommand is the command that stops the service.
func (s Service) StopCommand() string {
	return "ng service stop " + s.Name
}

// LogsCommand is the command that shows what the service's container logged, which says why it never got ready.
func (s Service) LogsCommand() string {
	return "docker logs " + s.Container()
}

// ServiceCopy is one copy of a service's folder: its service.toml, read, and its ng-service script.
type ServiceCopy struct {
	// Where names the folder to the user.
	Where   string
	Service Service
	Script  []byte
}

// Same reports whether two copies run as one service: the same name, settings and script, however service.toml is written.
func (c ServiceCopy) Same(other ServiceCopy) bool {
	return c.Service.Name == other.Service.Name && c.Service.settings() == other.Service.settings() && bytes.Equal(c.Script, other.Script)
}

// PickServiceCopy is the one service that copies of a name describe, and refuses copies that differ, naming two that do.
// copies holds at least one.
func PickServiceCopy(copies []ServiceCopy) (ServiceCopy, *Diagnostic) {
	first := copies[0]
	for _, other := range copies[1:] {
		if !first.Same(other) {
			return ServiceCopy{}, &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "Two copies of " + first.Service.Name + " differ",
				Detail:   first.Where + " and " + other.Where + " define it differently",
				Fix:      "make the two copies the same, or remove one",
			}
		}
	}
	return first, nil
}

// ServiceAction is one step of a service's start or stop.
type ServiceAction string

// The actions a service's start or stop plans. The names a start shares with an agent's are the same words.
const (
	ServiceCreateNetwork   ServiceAction = "create-network"
	ServiceRemoveContainer ServiceAction = "remove-container"
	ServiceCreateVolume    ServiceAction = "create-volume"
	ServiceCreateContainer ServiceAction = "create-container"
	ServiceCopyScript      ServiceAction = "copy-script"
	ServiceStartContainer  ServiceAction = "start-container"
	ServiceWaitForReady    ServiceAction = "wait-for-ready"
	ServiceStopContainer   ServiceAction = "stop-container"
)

// ServiceFound is what Docker holds of a service.
type ServiceFound struct {
	// Network means AgentNetwork is there.
	Network   bool
	Container ContainerState
	// Labels are what its container carries, and are nil when there is none.
	Labels map[string]string
	// ImageRead means the service's image is pulled and Volumes holds what it declares.
	ImageRead bool
	// Volumes are the paths the service's image keeps its data in, in order.
	Volumes []string
}

// ServicePlan is what a service's run does, in order.
type ServicePlan struct {
	Service Service
	Actions []ServiceAction
	// Volumes are the paths the container is made with a volume at, each named by Service.Volume.
	Volumes []string
	// ReadImage is set when the plan stopped short to have the image pulled and its volumes read: the run reads them, then plans again.
	ReadImage bool
	// Warnings is what the run will not do, and why.
	Warnings []Diagnostic
	Refused  *Diagnostic
}

// ServiceSpec is the container a service's start makes: on AgentNetwork, from its stock image, with a volume at each path.
type ServiceSpec struct {
	Service Service
	// Volumes are the paths its image keeps its data in, each mounted from the volume Service.Volume names.
	Volumes []string
}

// PlanServiceStart starts a service that does not run, making what is missing.
// A running one, or one Docker is restarting, is only asked whether it is ready, since a start that gave up waiting left it unchecked.
// A stopped container whose image or ports changed is made again, as is a dead one; its data stays in its volumes.
func PlanServiceStart(service Service, found ServiceFound) ServicePlan {
	plan := ServicePlan{Service: service}
	changed := found.Container != ContainerMissing && found.Labels[labelServiceSettings] != service.settings()
	switch {
	case found.Container.Up():
		if changed {
			plan.Warnings = append(plan.Warnings, Diagnostic{
				Severity: SeverityWarning,
				Reason:   ReasonOutdated,
				Summary:  service.Name + " runs an older image or ports than its service.toml names",
				Detail:   "a running service is left as it is",
				Fix:      "ng service restart " + service.Name,
			})
		}
		plan.Actions = []ServiceAction{ServiceWaitForReady}
		return plan
	case found.Container == ContainerMissing, found.Container == ContainerStopped, found.Container == ContainerDead:
	default:
		plan.Refused = &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  service.Name + " cannot be started from where its container stands",
			Detail:   "its container is " + string(found.Container),
			Fix:      service.StopCommand(),
		}
		return plan
	}
	create := found.Container == ContainerMissing || found.Container == ContainerDead || changed
	if create && !found.ImageRead {
		plan.ReadImage = true
		return plan
	}
	if !found.Network {
		plan.Actions = append(plan.Actions, ServiceCreateNetwork)
	}
	if create {
		if found.Container != ContainerMissing {
			plan.Actions = append(plan.Actions, ServiceRemoveContainer)
		}
		if len(found.Volumes) > 0 {
			plan.Actions = append(plan.Actions, ServiceCreateVolume)
			plan.Volumes = found.Volumes
		}
		plan.Actions = append(plan.Actions, ServiceCreateContainer)
	}
	plan.Actions = append(plan.Actions, ServiceCopyScript, ServiceStartContainer, ServiceWaitForReady)
	return plan
}

// PlanServiceStop stops a container that is there and may run, a restarting or paused one too. A stopped, dead or missing one plans nothing.
func PlanServiceStop(found ServiceFound) []ServiceAction {
	if found.Container == ContainerMissing || found.Container == ContainerStopped || found.Container == ContainerDead {
		return nil
	}
	return []ServiceAction{ServiceStopContainer}
}

// Restarted is what a service stands as once its stop is applied, for its start to plan on: stopped, when the stop acted on it.
func (f ServiceFound) Restarted() ServiceFound {
	if len(PlanServiceStop(f)) > 0 {
		f.Container = ContainerStopped
	}
	return f
}

// StopWarning names the running agents that use the service, then asks whether to stop it.
func (s Service) StopWarning(users []Agent) Warning {
	lines := []string{s.Name + " is used by:"}
	for _, user := range users {
		lines = append(lines, "  · "+user.Named())
	}
	lines = append(lines, "They lose their connection to it until it starts again. Their data is kept.")
	return Warning{Lines: lines, Question: "Stop " + s.Name + "?"}
}

// Stopped says what a service's stop that was neither refused nor declined did. found means the service had a container.
func (s Service) Stopped(found bool, applied []ServiceAction) string {
	return stopWords().say(s.Name, "service", found, slices.Contains(applied, ServiceStopContainer))
}

// Started says what a service's start or restart that got it ready did.
func (s Service) Started(applied []ServiceAction) string {
	switch {
	case slices.Contains(applied, ServiceStopContainer):
		return "Restarted " + s.Name + "."
	case slices.Contains(applied, ServiceStartContainer):
		return "Started " + s.Name + "."
	}
	return s.Name + " is already running."
}

// Steps is the plan's actions as the user is shown them. Making the volumes and the container is one step,
// as is making a changed container again.
func (p ServicePlan) Steps() Steps[ServiceAction] {
	return stepsOf(p.Actions, func(i int) string { return p.stepName(p.Actions[i]) })
}

func (p ServicePlan) stepName(action ServiceAction) string {
	container := p.Service.Container()
	switch action {
	case ServiceCreateNetwork:
		return "Creating network " + AgentNetwork
	case ServiceRemoveContainer, ServiceCreateVolume, ServiceCreateContainer:
		return "Creating " + container + " from " + p.Service.Image
	case ServiceCopyScript:
		return "Copying " + ServiceScriptName + " into " + container
	case ServiceStartContainer:
		return "Starting " + container
	case ServiceWaitForReady:
		return "Waiting for " + p.Service.Name + " to say ready"
	case ServiceStopContainer:
		return "Stopping " + container
	}
	return string(action)
}

// UsersChanged is why a stop changed nothing: an agent began to use the service, or it began to run, after the user was asked or no one needed to be.
func (s Service) UsersChanged() Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonOutdated,
		Summary:  "The agents that use " + s.Name + " changed before it could be stopped",
		Detail:   "nothing was stopped, so no agent you were not asked about is cut off",
		Fix:      "run this again, to be asked about every agent that uses it now",
	}
}
