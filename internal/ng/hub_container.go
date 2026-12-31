package ng

import (
	"slices"
	"strings"
)

const (
	// hubWord names the hub, and no agent may take it, alone or as the start of a name.
	hubWord = "hub"
	// labelHub names the hub a container is, by its container's name, and labelVersion the ng it was made for.
	labelHub     = "ng.hub"
	labelVersion = "ng.version"
	// A release's hub and a build's are kept apart, so neither removes the other's older images.
	hubRepository      = "ng-hub"
	hubBuildRepository = "ng-hub-build"
	hubVolumeWord      = "store"
	// HubMemory bounds the memory of the hub's container.
	HubMemory = "512m"
	// HubPIDs bounds the processes of the hub's container.
	HubPIDs = 256
	// HubStoreDir is where the hub's container mounts its volume.
	HubStoreDir = "/data"
)

// HubLine says whose hub one is: the one every release of ng shares, or one build's own.
type HubLine string

// The lines a hub can be on.
const (
	ReleaseHub HubLine = "release"
	BuildHub   HubLine = "build"
)

// StopRemoves reports whether stopping the hub also removes it, its store and its image.
// A build's hub is a QA build's alone, and the next build makes another.
func (l HubLine) StopRemoves() bool {
	return l == BuildHub
}

// Hub is the hub an ng wants: its container, its store's volume, the image it runs, and the version of that ng.
type Hub struct {
	Container string
	Volume    string
	Image     Image
	Version   string
}

// HubFor is the hub of the ng whose version is running, run from image.
// Every release shares one hub, whose store outlives an update; a build that is no release has one of its own, named by its image's hash.
func HubFor(running string, image Image) Hub {
	if _, release := ParseVersion(running); release {
		image.Repository = hubRepository
		return Hub{Container: hubContainerName(hubWord), Volume: hubVolume(""), Image: image, Version: running}
	}
	image.Repository = hubBuildRepository
	hash := image.Hash()
	return Hub{Container: hubContainerName(hubWord + "-" + hash), Volume: hubVolume(hash), Image: image, Version: running}
}

func hubContainerName(name string) string {
	return Agent{Target: name}.Container()
}

func hubVolume(hash string) string {
	volume := hubContainerName(hubWord) + "-" + hubVolumeWord
	if hash != "" {
		volume += "-" + hash
	}
	return volume
}

// Line says whose hub this is, from the version of the ng that wants it.
func (h Hub) Line() HubLine {
	if _, release := ParseVersion(h.Version); release {
		return ReleaseHub
	}
	return BuildHub
}

// Labels are what the hub's container, volume and image carry.
func (h Hub) Labels() map[string]string {
	return map[string]string{labelOwned: owned, labelHub: h.Container, labelVersion: h.Version}
}

// Selector is the labels that find this hub's container and volume, whatever version made them.
func (h Hub) Selector() map[string]string {
	return map[string]string{labelOwned: owned, labelHub: h.Container}
}

// ContainerHealth is what a container's health check last said, as Docker words it. The zero value is a container with no check.
type ContainerHealth string

// The answers a health check can have.
const (
	HealthNone      ContainerHealth = ""
	HealthStarting  ContainerHealth = "starting"
	HealthHealthy   ContainerHealth = "healthy"
	HealthUnhealthy ContainerHealth = "unhealthy"
)

// HubContainer is the hub's container as Docker describes it. Its State is ContainerMissing when there is none.
type HubContainer struct {
	State ContainerState
	// Image is the tag the container was made from.
	Image   string
	Health  ContainerHealth
	Version string
}

// Found is this hub's container among containers, by its name and its label, so a container only named so is not it.
func (h Hub) Found(containers []AgentContainer) HubContainer {
	for _, c := range containers {
		if h.isHub(c) {
			return HubContainer{State: c.State, Image: c.Image, Health: c.Health, Version: c.Labels[labelVersion]}
		}
	}
	return HubContainer{}
}

func (h Hub) isHub(c AgentContainer) bool {
	return c.Name == h.Container && c.Labels[labelOwned] == owned && c.Labels[labelHub] == h.Container
}

// HubSnapshot is what Docker holds of a hub.
type HubSnapshot struct {
	// Image means the image this hub runs is built.
	Image     bool
	Volume    bool
	Container HubContainer
}

// HubAction is one step of bringing up or stopping a hub.
type HubAction string

// The steps, in the order they are taken.
const (
	BuildHubImage HubAction = "build-hub-image"
	// CreateHubVolume makes the volume the hub's store is kept on, which outlives its container.
	CreateHubVolume    HubAction = "create-hub-volume"
	StopHubContainer   HubAction = "stop-hub-container"
	RemoveHubContainer HubAction = "remove-hub-container"
	CreateHubContainer HubAction = "create-hub-container"
	StartHubContainer  HubAction = "start-hub-container"
	RemoveHubVolume    HubAction = "remove-hub-volume"
	RemoveHubImage     HubAction = "remove-hub-image"
)

// PlanHub is what brings this hub up from what Docker holds, and why it is left as it is when it is.
// A hub another ng made is made again, keeping its store, unless a newer release made it: an older hub refuses a store a newer one upgraded.
func PlanHub(hub Hub, found HubSnapshot) ([]HubAction, *Diagnostic) {
	c := found.Container
	switch c.State {
	case ContainerMissing, ContainerStopped, ContainerRunning, ContainerRestarting:
	default:
		return nil, hub.unusable(c.State)
	}
	if c.State != ContainerMissing && c.Image != hub.Image.Tag() {
		if hub.newerThanThis(c) {
			return nil, hub.newer(c)
		}
		return append(hub.made(found), RemoveHubContainer, CreateHubContainer, StartHubContainer), nil
	}
	switch c.State {
	case ContainerMissing:
		return append(hub.made(found), CreateHubContainer, StartHubContainer), nil
	case ContainerStopped:
		return []HubAction{StartHubContainer}, nil
	}
	return nil, nil
}

// made is what must be there before the hub's container is made.
func (h Hub) made(found HubSnapshot) []HubAction {
	var actions []HubAction
	if !found.Image {
		actions = append(actions, BuildHubImage)
	}
	if !found.Volume {
		actions = append(actions, CreateHubVolume)
	}
	return actions
}

func (h Hub) newerThanThis(c HubContainer) bool {
	running, release := ParseVersion(h.Version)
	made, madeByRelease := ParseVersion(c.Version)
	return release && madeByRelease && made.Compare(running) > 0
}

// PlanHubStop is what stops this hub. A release's hub keeps its container and store; a build's is removed, with its store and image.
func PlanHubStop(hub Hub, found HubSnapshot) []HubAction {
	if !hub.Line().StopRemoves() {
		if found.Container.State == ContainerMissing || found.Container.State == ContainerStopped {
			return nil
		}
		return []HubAction{StopHubContainer}
	}
	var actions []HubAction
	if found.Container.State != ContainerMissing {
		actions = append(actions, RemoveHubContainer)
	}
	if found.Volume {
		actions = append(actions, RemoveHubVolume)
	}
	if found.Image {
		actions = append(actions, RemoveHubImage)
	}
	return actions
}

// HubState is how a hub stands, as the user is told it. The zero value is a hub ng has not looked at yet.
type HubState string

// The states a hub can be in.
const (
	HubUnknown    HubState = ""
	HubMissing    HubState = "missing"
	HubStopped    HubState = "stopped"
	HubStarting   HubState = "starting"
	HubRestarting HubState = "restarting"
	// HubOtherVersion is a hub another ng made, which the next start makes again unless a newer release made it.
	HubOtherVersion HubState = "other-version"
	HubAnswering    HubState = "answering"
	HubNotAnswering HubState = "not-answering"
)

// HubReport is how this ng's hub stands, and the other builds' hubs Docker holds.
type HubReport struct {
	Container string   `json:"container"`
	Volume    string   `json:"volume"`
	State     HubState `json:"state"`
	// Version is the ng its container was made for, and Wanted is this ng's.
	Version string `json:"version,omitempty"`
	Wanted  string `json:"wanted"`
	// Problem says what is wrong and its fix, and is nil when the hub answers as this ng's.
	Problem *Diagnostic `json:"diagnostic,omitempty"`
	Others  []OtherHub  `json:"others"`
}

// Report is how this hub stands, from its container.
func (h Hub) Report(c HubContainer) HubReport {
	report := HubReport{Container: h.Container, Volume: h.Volume, Version: c.Version, Wanted: h.Version}
	report.State, report.Problem = h.stateOf(c)
	return report
}

func (h Hub) stateOf(c HubContainer) (HubState, *Diagnostic) {
	switch {
	case c.State == ContainerMissing:
		return HubMissing, h.notUp("There is no hub "+h.Container, "makes it")
	case c.State != ContainerRunning && c.State != ContainerStopped && c.State != ContainerRestarting:
		return HubNotAnswering, h.unusable(c.State)
	case c.Image != h.Image.Tag() && h.newerThanThis(c):
		return HubOtherVersion, h.newer(c)
	case c.Image != h.Image.Tag():
		return HubOtherVersion, h.notUp("The hub "+h.Container+" is "+madeBy(c.Version)+", not this ng's "+h.Version, "makes it again as this ng's, keeping its store")
	case c.State == ContainerStopped:
		return HubStopped, h.notUp("The hub "+h.Container+" is stopped", "starts it")
	case c.State == ContainerRestarting:
		return HubRestarting, h.settling("Docker is starting the hub "+h.Container+" again", "It stopped, and Docker starts it again until ng hub stop stops it.")
	case c.Health == HealthHealthy:
		return HubAnswering, nil
	case c.Health == HealthUnhealthy:
		return HubNotAnswering, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotRunning,
			Summary:  "The hub " + h.Container + " runs and does not answer",
			Fix:      "ng hub logs",
		}
	}
	return HubStarting, h.settling("The hub "+h.Container+" is starting", "It answers once its health check passes.")
}

// notUp is a hub not up as this ng wants it, which the next agent's start brings up. does is what that start does to it.
func (h Hub) notUp(summary, does string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotRunning,
		Summary:  summary,
		Detail:   "The next agent's start " + does + ".",
		Fix:      "ng start <kind> <ticket-or-name>",
	}
}

// settling is a hub Docker is bringing up by itself, whose log says how it goes.
func (h Hub) settling(summary, detail string) *Diagnostic {
	return &Diagnostic{Severity: SeverityWarning, Reason: ReasonNotRunning, Summary: summary, Detail: detail, Fix: "ng hub logs"}
}

func (h Hub) newer(c HubContainer) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonOutdated,
		Summary:  "The hub " + h.Container + " is " + madeBy(c.Version) + ", newer than this ng's " + h.Version,
		Detail:   "This ng leaves it as it is, as an older hub cannot read the store a newer one wrote.",
		Fix:      "ng update",
	}
}

func (h Hub) unusable(state ContainerState) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "The hub " + h.Container + " is " + Printable(string(state)) + ", which ng does not change",
		Detail:   "Removing its container keeps its store.",
		Fix:      "docker container rm --force " + ShellWord(h.Container),
	}
}

func madeBy(version string) string {
	if version == "" {
		return "another ng's"
	}
	return "ng " + Printable(version) + "'s"
}

// Words says how the hub stands, in one line.
func (r HubReport) Words() string {
	if r.Problem != nil {
		return r.Problem.Summary
	}
	return "The hub " + r.Container + " runs, answers, and is this ng's"
}

// OtherHub is another build's hub that Docker holds, with the commands that remove it. ng never removes it itself.
type OtherHub struct {
	Container      string         `json:"container"`
	State          ContainerState `json:"state"`
	Version        string         `json:"version"`
	RemoveCommands []string       `json:"remove_commands"`
}

// Others is every other build's hub among containers. The releases' hub is never one, as no command ng prints removes it.
func (h Hub) Others(containers []AgentContainer) []OtherHub {
	buildPrefix := hubContainerName(hubWord) + "-"
	var others []OtherHub
	for _, c := range containers {
		hash, build := strings.CutPrefix(c.Name, buildPrefix)
		if !build || c.Name == h.Container || c.Labels[labelOwned] != owned || c.Labels[labelHub] != c.Name {
			continue
		}
		commands := []string{
			"docker container rm --force " + ShellWord(c.Name),
			"docker volume rm " + ShellWord(hubVolume(hash)),
		}
		if c.Image != "" {
			commands = append(commands, "docker image rm "+ShellWord(c.Image))
		}
		others = append(others, OtherHub{Container: c.Name, State: c.State, Version: Printable(c.Labels[labelVersion]), RemoveCommands: commands})
	}
	return others
}

// Stopped says what stopping the hub did, from the actions its stop took.
func (h Hub) Stopped(actions []HubAction) string {
	switch {
	case slices.Contains(actions, StopHubContainer):
		return "Stopped the hub " + h.Container + ". Its store " + h.Volume + " is kept, and the next agent's start starts it again."
	case len(actions) > 0:
		return "Removed the hub " + h.Container + " of this build of ng, with its store and image."
	case h.Line().StopRemoves():
		return "This build of ng has no hub."
	}
	return "The hub " + h.Container + " is not running."
}
