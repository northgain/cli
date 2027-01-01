package ng

import (
	"encoding/binary"
	"net/netip"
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
	hubNetworkWord     = "network"
	// HubMemory bounds the memory of the hub's container.
	HubMemory = "512m"
	// HubPIDs bounds the processes of the hub's container.
	HubPIDs = 256
	// HubStoreDir is where the hub's container mounts its volume.
	HubStoreDir = "/data"
	// HubStoreFile is the file of the hub's store in its container, which its image serves and ng changes there.
	HubStoreFile = HubStoreDir + "/hub.db"
)

// HubLine says whose hub one is: the one every release of ng shares, or one build's own.
type HubLine string

// The lines a hub can be on.
const (
	ReleaseHub HubLine = "release"
	BuildHub   HubLine = "build"
)

// Hub is the hub an ng wants: its container, its store's volume, the image it runs, and the version of that ng.
type Hub struct {
	Container string
	Volume    string
	// Network is the agents' network this hub is on: every agent made to reach it is on it too.
	Network string
	Image   Image
	Version string
	Line    HubLine
}

// HubFor is the hub of the ng whose version is running, run from image.
// Every release shares one hub, whose store outlives an update; a build that is no release has one of its own, named by its image's hash.
func HubFor(running string, image Image) Hub {
	if _, release := ParseVersion(running); release {
		image.Repository = hubRepository
		return Hub{Container: hubContainerName(hubWord), Volume: hubVolume(""), Network: hubNetwork(""), Image: image, Version: running, Line: ReleaseHub}
	}
	image.Repository = hubBuildRepository
	hash := image.Hash()
	return Hub{Container: hubContainerName(hubWord + "-" + hash), Volume: hubVolume(hash), Network: hubNetwork(hash), Image: image, Version: running, Line: BuildHub}
}

func hubContainerName(name string) string {
	return Agent{Target: name}.Container()
}

// probeSuffix ends the name of the network made for a moment to find a free subnet for a hub's.
const probeSuffix = "-probe"

// ProbeNetwork is the network made for a moment to find a free subnet for the hub's.
func (h Hub) ProbeNetwork() string {
	return h.Network + probeSuffix
}

func hubVolume(hash string) string {
	return hubThing(hubVolumeWord, hash)
}

func hubNetwork(hash string) string {
	return hubThing(hubNetworkWord, hash)
}

// hubThing names what a hub keeps beside its container: a release's alone, a build's after its hash.
func hubThing(word, hash string) string {
	name := hubContainerName(hubWord) + "-" + word
	if hash != "" {
		name += "-" + hash
	}
	return name
}

// Labels are what the hub's container and volume carry.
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
	return c.Name == h.Container && labelledHub(c)
}

// labelledHub is a container ng made as the hub its name says, so a container only named as one is not it.
func labelledHub(c AgentContainer) bool {
	return c.Labels[labelOwned] == owned && c.Labels[labelHub] == c.Name
}

// HubSnapshot is what Docker holds of a hub.
type HubSnapshot struct {
	// Image means the image this hub runs is built.
	Image  bool
	Volume bool
	// Network means the hub's network is there, and NetworkInUse that a container other than the hub is on it.
	Network      bool
	NetworkInUse bool
	Container    HubContainer
	// LaunchAgent means this Mac holds the LaunchAgent that keeps the hub's ng run going. Only a build's stop asks.
	LaunchAgent bool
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
	RemoveHubNetwork   HubAction = "remove-hub-network"
	RemoveHubImage     HubAction = "remove-hub-image"
	RemoveLaunchAgent  HubAction = "remove-launch-agent"
)

// PlanHub is what brings this hub up from what Docker holds, and why it is left as it is when it is: refused, or running and failing, which no start mends.
// A hub another ng made is made again, keeping its store, unless a newer release made it: an older hub refuses a store a newer one upgraded.
func PlanHub(hub Hub, found HubSnapshot) ([]HubAction, *Diagnostic) {
	state, problem := hub.stateOf(found.Container)
	switch {
	case state == HubUnusable, state == HubNotAnswering, state == HubRestarting, problem != nil && problem.Reason == ReasonOutdated:
		return nil, problem
	case state == HubMissing:
		return append(hub.made(found), CreateHubContainer, StartHubContainer), nil
	case state == HubOtherVersion:
		return append(hub.made(found), RemoveHubContainer, CreateHubContainer, StartHubContainer), nil
	case state == HubStopped:
		return []HubAction{StartHubContainer}, nil
	}
	return nil, nil
}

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

// PlanHubStop is what stops this hub. A release's hub keeps its container and store; a build's is removed, with its store, its image and its LaunchAgent.
func PlanHubStop(hub Hub, found HubSnapshot) []HubAction {
	if hub.Line != BuildHub {
		if found.Container.State == ContainerMissing || found.Container.State == ContainerStopped {
			return nil
		}
		return []HubAction{StopHubContainer}
	}
	var actions []HubAction
	if found.LaunchAgent {
		actions = append(actions, RemoveLaunchAgent)
	}
	if found.Container.State != ContainerMissing {
		actions = append(actions, RemoveHubContainer)
	}
	if found.Volume {
		actions = append(actions, RemoveHubVolume)
	}
	// Docker would remove the network under a stopped agent this build made, which could then never start again, so it waits until no agent is on it.
	if found.Network && !found.NetworkInUse {
		actions = append(actions, RemoveHubNetwork)
	}
	if found.Image {
		actions = append(actions, RemoveHubImage)
	}
	return actions
}

// HubState is how a hub stands, as the user is told it.
type HubState string

// The states a hub can be in.
const (
	HubUnknown    HubState = "unknown"
	HubMissing    HubState = "missing"
	HubStopped    HubState = "stopped"
	HubStarting   HubState = "starting"
	HubRestarting HubState = "restarting"
	// HubOtherVersion is a hub another ng made, which the next start makes again unless a newer release made it.
	HubOtherVersion HubState = "other-version"
	HubAnswering    HubState = "answering"
	HubNotAnswering HubState = "not-answering"
	// HubUnusable is a hub in a state ng does not change, such as paused, which the user removes.
	HubUnusable HubState = "unusable"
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
	// LaunchAgents is the other builds' LaunchAgents on this Mac, each named by its program's place and not by its hub.
	LaunchAgents []OtherLaunchAgent `json:"launch_agents"`
	// LaunchAgentsProblem is why ng could not list them, and is nil when it could.
	LaunchAgentsProblem *Diagnostic `json:"launch_agents_diagnostic,omitempty"`
}

// Report is how this hub stands, from its container.
func (h Hub) Report(c HubContainer) HubReport {
	report := HubReport{Container: h.Container, Volume: h.Volume, Version: c.Version, Wanted: h.Version}
	report.State, report.Problem = h.stateOf(c)
	return report
}

func (h Hub) stateOf(c HubContainer) (HubState, *Diagnostic) {
	other := c.Image != h.Image.Tag()
	switch {
	case c.State == ContainerMissing:
		return HubMissing, h.notUp("There is no hub "+h.Container, "makes it")
	case c.State != ContainerRunning && c.State != ContainerStopped && c.State != ContainerRestarting:
		return HubUnusable, h.unusable(c.State)
	case other && h.newerThanThis(c):
		return HubOtherVersion, h.newer(c)
	case other:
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

// Others is every other build's hub among containers, and every build's network among networks whose hub is gone, a probe left by a make cut short too.
// The releases' hub is never one, as no command ng prints removes it. A network is removed only once no agent was made to reach its hub,
// as Docker removes it under a stopped agent, which could then never start again.
func (h Hub) Others(containers []AgentContainer, networks []string) []OtherHub {
	buildPrefix := hubContainerName(hubWord) + "-"
	reached := map[string]bool{}
	for _, c := range containers {
		if agent, ok := AgentFromLabels(c.Labels); ok && agent.Hub != "" {
			reached[agent.Hub] = true
		}
	}
	// left is the networks each other build's hub may have its network removed, in the order Docker listed them.
	left := map[string][]string{}
	var gone []string
	networkPrefix := hubNetwork("") + "-"
	for _, network := range networks {
		hash, build := strings.CutPrefix(strings.TrimSuffix(network, probeSuffix), networkPrefix)
		container := hubContainerName(hubWord + "-" + hash)
		if !build || container == h.Container || reached[container] {
			continue
		}
		if _, seen := left[container]; !seen {
			gone = append(gone, container)
		}
		left[container] = append(left[container], network)
	}
	var others []OtherHub
	for _, c := range containers {
		hash, build := strings.CutPrefix(c.Name, buildPrefix)
		if !build || c.Name == h.Container || !labelledHub(c) {
			continue
		}
		commands := []string{
			"docker container rm --force " + ShellWord(c.Name),
			"docker volume rm " + ShellWord(hubVolume(hash)),
		}
		for _, network := range left[c.Name] {
			commands = append(commands, "docker network rm "+ShellWord(network))
		}
		delete(left, c.Name)
		if c.Image != "" {
			commands = append(commands, "docker image rm "+ShellWord(c.Image))
		}
		others = append(others, OtherHub{Container: c.Name, State: c.State, Version: Printable(c.Labels[labelVersion]), RemoveCommands: commands})
	}
	for _, container := range gone {
		if networks, still := left[container]; still {
			other := OtherHub{Container: container, State: ContainerMissing}
			for _, network := range networks {
				other.RemoveCommands = append(other.RemoveCommands, "docker network rm "+ShellWord(network))
			}
			others = append(others, other)
		}
	}
	return others
}

// removed names what each of actions removed, so a stop that failed part way names only what is gone.
func (h Hub) removed(actions []HubAction) string {
	var gone []string
	for _, action := range actions {
		switch action {
		case RemoveHubContainer:
			gone = append(gone, "its container "+h.Container)
		case RemoveHubVolume:
			gone = append(gone, "its store "+h.Volume)
		case RemoveHubNetwork:
			gone = append(gone, "its network "+h.Network)
		case RemoveHubImage:
			gone = append(gone, "its image "+h.Image.Tag())
		case RemoveLaunchAgent:
			gone = append(gone, "the LaunchAgent that kept its ng run going")
		}
	}
	return InWords(gone)
}

// Stopped says what stopping the hub did, from the actions its stop took.
func (h Hub) Stopped(actions []HubAction) string {
	switch {
	case slices.Contains(actions, StopHubContainer):
		return "Stopped the hub " + h.Container + ". Its store " + h.Volume + " is kept, and the next agent's start starts it again."
	case slices.Equal(actions, []HubAction{RemoveLaunchAgent}):
		return "Removed the LaunchAgent that kept this build's ng run going. It has no hub."
	case len(actions) > 0:
		return "Removed this build's hub: " + h.removed(actions) + "."
	case h.Line == BuildHub:
		return "This build of ng has no hub."
	}
	return "The hub " + h.Container + " is not running."
}

// HubPort is the port the hub listens on, on its network.
const HubPort = 7878

// smallestHubNetwork is the most prefix bits a hub's network may have: its lower half holds the gateway and the hub, and its upper half eight agents.
const smallestHubNetwork = 28

// HubNetwork is how a hub's network lays out its subnet: Docker's gateway first, then the hub, and every agent in the upper half,
// so no agent ever takes the hub's address, even while the hub is down.
type HubNetwork struct {
	Subnet  netip.Prefix
	Gateway netip.Addr
	Hub     netip.AddrPort
	Agents  netip.Prefix
}

// LayOutHubNetwork lays out subnet, an IPv4 network of at least 16 addresses, named by its first address.
func LayOutHubNetwork(subnet netip.Prefix) (HubNetwork, bool) {
	if !subnet.Addr().Is4() || subnet.Bits() > smallestHubNetwork || subnet.Masked() != subnet {
		return HubNetwork{}, false
	}
	gateway := subnet.Addr().Next()
	half := subnet.Bits() + 1
	first := subnet.Addr().As4()
	var upper [4]byte
	binary.BigEndian.PutUint32(upper[:], binary.BigEndian.Uint32(first[:])+1<<(32-half))
	return HubNetwork{
		Subnet:  subnet,
		Gateway: gateway,
		Hub:     netip.AddrPortFrom(gateway.Next(), HubPort),
		Agents:  netip.PrefixFrom(netip.AddrFrom4(upper), half),
	}, true
}
