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
	labelServiceRepo     = "ng.service-repo"
	labelServiceSettings = "ng.service-settings"
	labelVolumePath      = "ng.volume-path"
	// labelUses, then a service's repo and name, marks an agent's container as using that repo's service.
	labelUses = "ng.uses."
	used      = "1"

	// nameHash is how many hex digits of a hash tell a container's cut name from another's.
	nameHash = 8
	// volumeHash is more, since one image's author picks its paths and must not come to another service's volume by trying many.
	volumeHash = 32
	// maxHostname is the longest name agents can reach a container by.
	maxHostname = 63
	// settingsHash is how many hex digits of a service's image and ports its container's label keeps.
	settingsHash = 16
)

// Container is the name of the service's one container, which every agent of its repo shares: the repo's owner and name, then the service's.
// A name too long to reach the container by has its repo cut, and a hash of the whole repo after it.
func (s Service) Container() string {
	repo := strings.ReplaceAll(strings.ToLower(s.Repo.Path()), "/", "-")
	if name := servicePrefix + repo + "-" + s.Name; len(name) <= maxHostname {
		return name
	}
	end := "-" + hashOf(nameHash, s.repoKey()) + "-" + s.Name
	return servicePrefix + strings.TrimRight(repo[:maxHostname-len(servicePrefix)-len(end)], "-._") + end
}

// Volume names the volume the service keeps the data of path in, by the path and not its place in the image's list, so a new image that adds one moves no data.
// Its hash holds the whole repo too, since two services whose containers would share a name must never share data.
func (s Service) Volume(path string) string {
	return s.Container() + "-" + hashOf(volumeHash, s.repoKey(), s.Name, path)
}

// Named is how the service is named to the user where its repo may be in doubt.
func (s Service) Named() string {
	return s.Name + " of " + s.Repo.Path()
}

// repoKey is the same however the repo's address was written, so one repo never has two containers of one service.
func (s Service) repoKey() string {
	return strings.ToLower(s.Repo.Name)
}

func hashOf(digits int, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])[:digits]
}

// Labels are what the service's container carries. The settings label changes with its image and ports, so a changed service.toml is seen.
func (s Service) Labels() map[string]string {
	labels := s.selector()
	labels[labelServiceSettings] = s.settings()
	return labels
}

// VolumeLabels are what the volume of path carries.
func (s Service) VolumeLabels(path string) map[string]string {
	labels := s.selector()
	labels[labelVolumePath] = path
	return labels
}

func (s Service) selector() map[string]string {
	labels := ServiceSelector(s.Name)
	labels[labelServiceRepo] = s.Repo.Name
	return labels
}

// ServiceSelector finds what ng made for the services named name, whatever repo each is of: their containers and their volumes.
func ServiceSelector(name string) map[string]string {
	return map[string]string{labelOwned: owned, labelService: name}
}

// UsersSelector finds the containers of agents that use the service.
func (s Service) UsersSelector() map[string]string {
	return map[string]string{labelOwned: owned, labelUses + s.repoKey() + "/" + s.Name: used}
}

// ServiceFromLabels is the repo and the name of the service a container's labels say it is. It reports false for a container that is no service's.
func ServiceFromLabels(labels map[string]string) (Service, bool) {
	name := labels[labelService]
	repo, err := ParseRepo("https://" + labels[labelServiceRepo])
	if err != nil || labels[labelOwned] != owned || CheckServiceName(name) != nil {
		return Service{}, false
	}
	return Service{Repo: repo, Name: name}, true
}

// NameTaken is why ng cannot work on the service when the container of its name, which carries labels, is another service's, or nil.
// Dashes join a repo's owner and name to the service's, so two services can come to one name, as a/b-c and a-b/c do.
func (s Service) NameTaken(labels map[string]string) *Diagnostic {
	holder, ok := ServiceFromLabels(labels)
	if !ok || holder.Name == s.Name && holder.Repo.Is(s.Repo) {
		return nil
	}
	detail := "only one of them can have a container at a time"
	if holder.Name == s.Name && strings.EqualFold(holder.Repo.Path(), s.Repo.Path()) {
		detail += "; if they are one repo, its checkouts' origins name two hosts, and ng counts each host apart"
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  s.Name + " of " + s.Repo.Name + " needs the container name " + s.Container() + ", which " + holder.Name + " of " + holder.Repo.Name + " has",
		Detail:   detail,
		Fix:      holder.StopCommand() + " && docker container rm " + s.Container(),
	}
}

// settings stands for everything service.toml says of the service, so two that differ in any of it differ here.
func (s Service) settings() string {
	ports := make([]string, len(s.Ports))
	for i, port := range s.Ports {
		ports[i] = strconv.Itoa(port)
	}
	return hashOf(settingsHash, s.Image, strings.Join(ports, ","))
}

// StopCommand is the command that stops the service, from any folder.
func (s Service) StopCommand() string {
	return "ng service stop " + s.Name + s.repoArgs()
}

func (s Service) restartCommand() string {
	return "ng service restart " + s.Name + s.repoArgs()
}

// repoArgs names the repo whole, since repos on two hosts may share an owner and a name.
func (s Service) repoArgs() string {
	return " " + string(repoFlag) + " " + s.Repo.Name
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
				Fix:      service.restartCommand(),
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
	lines := []string{s.Named() + " is used by:"}
	for _, user := range users {
		lines = append(lines, "  · "+user.Named())
	}
	lines = append(lines, "They lose their connection to it until it starts again. Their data is kept.")
	return Warning{Lines: lines, Question: "Stop " + s.Named() + "?"}
}

// Stopped says what a service's stop that was neither refused nor declined did. found means the service had a container.
func (s Service) Stopped(found bool, applied []ServiceAction) string {
	return stopWords().say(s.Named(), "service", found, slices.Contains(applied, ServiceStopContainer))
}

// Started says what a service's start or restart that got it ready did.
func (s Service) Started(applied []ServiceAction) string {
	switch {
	case slices.Contains(applied, ServiceStopContainer):
		return "Restarted " + s.Named() + "."
	case slices.Contains(applied, ServiceStartContainer):
		return "Started " + s.Named() + "."
	}
	return s.Named() + " is already running."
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
