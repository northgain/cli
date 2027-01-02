// Package agenttest holds fakes for tests of the agent use cases and of the commands that run them.
package agenttest

import (
	"archive/tar"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Docker is ng-base, a kind's own image, the hub's network and one agent's container, as a start sees them.
// Each call that changes something is recorded in Calls.
type Docker struct {
	// ImageThere is ng-base, and KindImageThere the kind's own image.
	ImageThere     bool
	KindImageThere bool
	// NetworkThere is the hub's network, on Subnet, or 172.18.0.0/16 when it is empty, and NetworkUsed means an agent is on it.
	NetworkThere bool
	Subnet       string
	NetworkUsed  bool
	// OtherNetworks are the networks ng made besides the hub's.
	OtherNetworks []string
	// HubKnows is what the hub's store knows, and HubErr what asking it fails with.
	HubKnows []ng.HubAgent
	HubErr   error
	// HubOwned is whose each worker is in the hub's store, and HandMoved means the worker moved there since ng looked.
	HubOwned  []ng.HubWorker
	HandMoved bool
	// Arch is Docker's server architecture, and is arm64 when empty.
	Arch      string
	Container ng.ContainerState
	Labels    map[string]string
	// Started is when Container last started. Each boot moves it on.
	Started time.Time
	// CameUp means a start resumed the harness before.
	CameUp bool
	// Waiting is each request that waits for the user, and WaitingErr what reading them fails with. Answered means another answered it since.
	Waiting    []ng.Approval
	WaitingErr error
	Answered   bool
	// Standing is what the hub says of every request, but for how it found its worker, which the first begin of each key sets.
	Standing ng.RequestStanding
	// BeginErr and LinkErr are what beginning a request and linking its worker fail with, and LinkRefused means the hub refuses the link.
	BeginErr    error
	LinkErr     error
	LinkRefused bool
	begun       map[string]ng.WorkerRun
	// Status is what the harness wrote, and Runs whether it runs now.
	Status  string
	Runs    bool
	RunsErr error
	// TicketStarted means a start told the tracker work on the agent's ticket has begun, and MarkErr is what recording it fails with.
	// MarkHangs makes recording it wait until it is given up on.
	TicketStarted bool
	MarkErr       error
	MarkHangs     bool
	// Harness is what the harness does once it is started.
	Harness HarnessBehaviour
	// BootFails is boot's last line when it stops before the sandbox is sealed.
	BootFails string
	// BootHangs makes boot wait until it is given up on.
	BootHangs bool
	// IdentityErr is what setting the name and email the agent commits with fails with.
	IdentityErr error
	// CloneErr is what cloning the agent's repo fails with, and CloneHangs makes it wait until it is given up on.
	CloneErr       error
	CloneHangs     bool
	BuildErr       error
	RemoveOlderErr error
	RemoveErr      error
	// Shown is what the harness shows, and ScreenJoined whether the last read of it asked for wrapped lines joined.
	Shown        string
	ScreenJoined bool
	// ScreenErr fails a read of what the harness shows.
	ScreenErr          error
	AttachErr          error
	QuitsWhileAttached bool
	// Replies is what each provider, by its ID, answers about the agent's login. One not named accepts it.
	Replies  map[string]ng.LoginReply
	LoginErr error
	Listed   []ng.AgentContainer
	ListErr  error
	// Activities is what each container's harness signalled, and ActivityErrs what reading it fails with.
	// Reading the one named by ActivityHangs ends only with its context.
	Activities    map[string]ng.Activity
	ActivityErrs  map[string]error
	ActivityHangs string
	// OnCall is told each call as it is recorded, so a test can cancel a start part way.
	OnCall func(call string)
	Calls  []string
	Spec   ng.ContainerSpec
	Files  []ng.AgentFile
	// WriteErr is what writing files into the home fails with.
	WriteErr error
	// Printed is what a read prints, by the folder it runs from, and ReadErr what every read fails with.
	Printed map[string]string
	ReadErr error
	// Heads is what each clone has checked out, by its container, a colon and its folder. Reading one not in it fails.
	Heads map[string]ng.CloneHead
	// Reads is each read run in an agent.
	Reads []ng.ReadSpec
	// Env is the agent container's environment.
	Env map[string]string
	// CutAt is where a copy into a reader stops, and CopyErr what it fails with.
	CutAt   string
	CopyErr error
	// ReadersThere is each reader there, and ReaderReadErr what a reader's read fails with.
	ReadersThere []ng.Reader
	// ReaderLists is how many times the readers were listed.
	ReaderLists   int
	ReaderReadErr error
	// RemoveReaderErr is what removing a reader fails with.
	RemoveReaderErr error
	readerSpecs     []ng.ReaderSpec
}

// FakeImage is the ID of the image the fake Docker says every agent container is made from.
const FakeImage = "sha256:fake"

// Scratch is the agent the tests work on: a worker named scratch on the fake harness, made to reach Hub with HubToken.
func Scratch() ng.Agent {
	return Joined(ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"})
}

// Joined is agent made to reach Hub with HubToken.
func Joined(agent ng.Agent) ng.Agent {
	agent.Hub, agent.HubToken = Hub().Container, ng.HashToken(ng.NewSecret(HubToken))
	return agent
}

// Container is a worker's container as Docker lists it.
func Container(target string, state ng.ContainerState) ng.AgentContainer {
	return ContainerOf(target, "worker", state)
}

// ContainerOf is an agent's container of a kind as Docker lists it.
func ContainerOf(target, kind string, state ng.ContainerState) ng.AgentContainer {
	agent := ng.Agent{Target: target, Kind: kind, Harness: "fake"}
	return ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: state}
}

// Ready is Docker holding the agent's container, running, with its harness ready, and the hub knowing it when it was made to reach Hub.
func Ready(agent ng.Agent) Docker {
	return Docker{Container: ng.ContainerRunning, Labels: agent.Labels(), Status: "ready", Runs: true, HubKnows: KnownTo(agent)}
}

// KnownTo is what Hub knows of agent: it, when it was made to reach Hub, as a start made it known.
func KnownTo(agent ng.Agent) []ng.HubAgent {
	if !agent.Reaches(Hub().Container) {
		return nil
	}
	return []ng.HubAgent{agent.HubAgent()}
}

// HarnessBehaviour is what a harness does once it is started.
type HarnessBehaviour int

// What a harness can do once it is started.
const (
	// BecomesReady writes ready and keeps running.
	BecomesReady HarnessBehaviour = iota
	// HangsUnready keeps running and never writes ready.
	HangsUnready
	// Quits ends before it writes ready, which stops the container.
	Quits
)

func (d *Docker) record(call string) {
	d.Calls = append(d.Calls, call)
	if d.OnCall != nil {
		d.OnCall(call)
	}
}

// ImageExists reports ImageThere for ng-base, and KindImageThere for any other image.
func (d *Docker) ImageExists(_ context.Context, image ng.Image) (bool, error) {
	return *d.there(image), nil
}

// BuildImage writes one line of output and makes the image there, unless BuildErr says it cannot.
func (d *Docker) BuildImage(_ context.Context, image ng.Image, output func(string)) error {
	d.record("build " + image.Repository)
	output("#1 building " + image.Repository)
	if d.BuildErr != nil {
		return d.BuildErr
	}
	*d.there(image) = true
	return nil
}

// RemoveOlderImages returns RemoveOlderErr.
func (d *Docker) RemoveOlderImages(_ context.Context, image ng.Image) error {
	d.record("remove-older " + image.Repository)
	return d.RemoveOlderErr
}

func (d *Docker) there(image ng.Image) *bool {
	if image.Repository == ng.BaseRepository {
		return &d.ImageThere
	}
	return &d.KindImageThere
}

// ServerArch is Arch, or arm64.
func (d *Docker) ServerArch(context.Context) (string, error) {
	if d.Arch == "" {
		return ng.BaseImageArch, nil
	}
	return d.Arch, nil
}

// HubNetworkExists reports NetworkThere.
func (d *Docker) HubNetworkExists(context.Context, ng.Hub) (bool, error) { return d.NetworkThere, nil }

// CreateHubNetwork makes the hub's network there.
func (d *Docker) CreateHubNetwork(_ context.Context, hub ng.Hub) error {
	d.record("create-network " + hub.Network)
	d.NetworkThere = true
	return nil
}

// HubNetwork lays out Subnet.
func (d *Docker) HubNetwork(context.Context, ng.Hub) (ng.HubNetwork, error) {
	subnet := cmp.Or(d.Subnet, "172.18.0.0/16")
	laid, ok := ng.LayOutHubNetwork(netip.MustParsePrefix(subnet))
	if !ok {
		return ng.HubNetwork{}, errors.New("a hub cannot be on " + subnet)
	}
	return laid, nil
}

// Networks names the hub's network when it is there, and OtherNetworks.
func (d *Docker) Networks(context.Context) ([]string, error) {
	networks := slices.Clone(d.OtherNetworks)
	if d.NetworkThere {
		networks = append(networks, Hub().Network)
	}
	return networks, nil
}

// NetworkInUse reports NetworkUsed.
func (d *Docker) NetworkInUse(context.Context, ng.Hub) (bool, error) { return d.NetworkUsed, nil }

// RemoveHubNetwork makes the network gone.
func (d *Docker) RemoveHubNetwork(_ context.Context, hub ng.Hub) error {
	d.record("remove-network " + hub.Network)
	d.NetworkThere = false
	return nil
}

// HubAgents reports HubKnows, or HubErr.
func (d *Docker) HubAgents(context.Context, ng.Hub) ([]ng.HubAgent, error) {
	return slices.Clone(d.HubKnows), d.HubErr
}

// HubWorkers reports HubOwned, or HubErr.
func (d *Docker) HubWorkers(context.Context, ng.Hub) ([]ng.HubWorker, error) {
	return slices.Clone(d.HubOwned), d.HubErr
}

// HandWorker moves the worker in HubOwned, unless HandMoved refuses it.
func (d *Docker) HandWorker(_ context.Context, _ ng.Hub, over ng.Handover) (bool, error) {
	d.record("hand-worker from " + over.From + " to " + over.To.Target)
	if d.HandMoved {
		return false, nil
	}
	d.HubOwned = slices.DeleteFunc(d.HubOwned, func(w ng.HubWorker) bool { return w.HubAgent == over.Worker })
	if over.To.Target != "" {
		d.HubOwned = append(d.HubOwned, ng.HubWorker{HubAgent: over.Worker, Orchestrator: over.To.Target})
	}
	return true, nil
}

// JoinHub makes agent known to the hub, unless HubErr says it cannot.
func (d *Docker) JoinHub(_ context.Context, _ ng.Hub, agent ng.HubAgent) error {
	d.record("join-hub " + agent.Target)
	if d.HubErr != nil {
		return d.HubErr
	}
	d.HubKnows = append(d.HubKnows, agent)
	// As in the store, a new token is a new agent, which has no orchestrator.
	if agent.TokenHash != d.Standing.WorkerToken {
		d.Standing.Owner, d.Standing.WorkerToken = "", agent.TokenHash
	}
	return nil
}

// LeaveHub has the hub forget agent with its token.
func (d *Docker) LeaveHub(_ context.Context, _ ng.Hub, agent ng.HubAgent) error {
	d.record("leave-hub " + agent.Target)
	d.HubKnows = slices.DeleteFunc(d.HubKnows, func(a ng.HubAgent) bool { return a == agent })
	return nil
}

// BeginRequest says Standing, with how key found the worker as it was first begun, unless BeginErr says it cannot.
func (d *Docker) BeginRequest(_ context.Context, _ ng.Hub, key string, run ng.WorkerRun) (ng.RequestStanding, error) {
	d.record("begin-request")
	if d.BeginErr != nil {
		return ng.RequestStanding{}, d.BeginErr
	}
	if d.begun == nil {
		d.begun = map[string]ng.WorkerRun{}
	}
	if _, begun := d.begun[key]; !begun {
		d.begun[key] = run
	}
	standing := d.Standing
	standing.LastRun, standing.WasRunning = d.begun[key].Started, d.begun[key].Running
	return standing, nil
}

// ShowRequest keeps what the user is asked about, unless BeginErr says the hub cannot.
func (d *Docker) ShowRequest(_ context.Context, _ ng.Hub, key string, shown ng.ApprovalDetails) error {
	d.record("show-request")
	if d.BeginErr != nil {
		return d.BeginErr
	}
	request := ng.HubRequest{Key: key, Orchestrator: Lead, OrchestratorToken: leadToken(), Worker: "scratch", State: ng.RequestTaken, Approval: ng.ApprovalWaiting}
	d.Waiting = append(d.Waiting, ng.Approval{HubRequest: request, Shown: shown.Encode()})
	return nil
}

// HubApprovals is Waiting, or WaitingErr.
func (d *Docker) HubApprovals(context.Context, ng.Hub) ([]ng.Approval, error) {
	return d.Waiting, d.WaitingErr
}

// DecideRequest closes a request of Waiting, and reports false for any other.
func (d *Docker) DecideRequest(_ context.Context, _ ng.Hub, key string, yes bool) (bool, error) {
	d.record(fmt.Sprintf("decide-request %t", yes))
	before := len(d.Waiting)
	d.Waiting = slices.DeleteFunc(slices.Clone(d.Waiting), func(a ng.Approval) bool { return a.Key == key })
	return len(d.Waiting) < before && !d.Answered, nil
}

// LinkWorker makes Lead the worker's orchestrator, unless LinkErr or LinkRefused says it cannot.
func (d *Docker) LinkWorker(_ context.Context, _ ng.Hub, _ string, token ng.TokenHash) (bool, error) {
	d.record("link-worker")
	if d.LinkErr != nil || d.LinkRefused {
		return false, d.LinkErr
	}
	d.Standing.Owner, d.Standing.WorkerToken = Lead, token
	return true, nil
}

// Lead is the orchestrator that makes the requests of the tests.
const Lead = "lead"

// LeadOn is Lead as it was started on target, a ticket or a name, known to the hub by the token it asks with.
func LeadOn(target string) ng.Agent {
	_, onTicket := ng.ParseTicket(target)
	return ng.Agent{Target: target, Kind: ng.OrchestratorKind, Harness: "fake", OnTicket: onTicket, Hub: Hub().Container, HubToken: leadToken()}
}

func leadToken() ng.TokenHash {
	return ng.HashToken(ng.NewSecret("lead-token"))
}

// Asked is Lead's request to do action to scratch, a start with an instruction, or to read all its workers or the children of its ticket.
func Asked(action ng.RequestAction) ng.HubRequest {
	request := ng.HubRequest{Key: "0123456789abcdef0123456789abcdef", Orchestrator: Lead, OrchestratorToken: leadToken(), Worker: "scratch", Action: action, State: ng.RequestTaken}
	switch action {
	case ng.RequestStart:
		request.Details = ng.StartDetails{Repos: &[]string{}, Instruction: "Fix the build."}.Encode()
	case ng.RequestRemove:
		request.Details = ng.RemoveDetails{}.Encode()
	case ng.RequestLogs:
		request.Details = ng.LogDetails{}.Encode()
	}
	if action.AboutAsker() {
		request.Worker = Lead
	}
	return request
}

// WaitsFor is Lead's request to do action, which waits for the user since StoppedAt and would do shown.
func WaitsFor(action ng.RequestAction, shown ng.ApprovalDetails) ng.Approval {
	request := Asked(action)
	request.Approval, request.MadeAt, request.AskedAt = ng.ApprovalWaiting, StoppedAt(), StoppedAt()
	return ng.Approval{HubRequest: request, Shown: shown.Encode()}
}

// FindAgent reports the agent Listed holds under target, or else Container, Labels and Started.
func (d *Docker) FindAgent(_ context.Context, target string) (ng.AgentContainer, error) {
	name := ng.Agent{Target: target}.Container()
	if at := slices.IndexFunc(d.Listed, func(c ng.AgentContainer) bool { return c.Name == name }); at >= 0 {
		return d.Listed[at], nil
	}
	return ng.AgentContainer{State: d.Container, Labels: maps.Clone(d.Labels), Started: d.Started}, nil
}

// ListAgents reports Listed, with the agent's own container when it is there and not listed already, or ListErr.
func (d *Docker) ListAgents(context.Context) ([]ng.AgentContainer, error) {
	listed := slices.Clone(d.Listed)
	if own, ok := ng.AgentFromLabels(d.Labels); ok && d.Container != ng.ContainerMissing &&
		!slices.ContainsFunc(listed, func(c ng.AgentContainer) bool { return c.Name == own.Container() }) {
		listed = append(listed, ng.AgentContainer{Name: own.Container(), Labels: maps.Clone(d.Labels), State: d.Container})
	}
	return listed, d.ListErr
}

// WatchAgents tells of no change, and ends with ctx.
func (d *Docker) WatchAgents(ctx context.Context, _ func()) error {
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // only its end matters
}

// WatchActivity tells of no change, and ends with ctx.
func (d *Docker) WatchActivity(ctx context.Context, _ string, _ func()) error {
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // only its end matters
}

// Probe is Docker not answering when ListErr is set, and working when it is not.
func (d *Docker) Probe(context.Context) (ng.Probe, error) {
	if d.ListErr != nil {
		return ng.Probe{State: ng.ProbeBroken, Saw: d.ListErr.Error()}, nil
	}
	return ng.Probe{State: ng.ProbeWorking}, nil
}

// CreateContainer makes a stopped container labelled as the spec's agent, and keeps the spec.
func (d *Docker) CreateContainer(_ context.Context, spec ng.ContainerSpec) error {
	d.record("create " + spec.Agent.Container())
	d.Spec, d.Container, d.Labels, d.Started = spec, ng.ContainerStopped, spec.Agent.Labels(), time.Time{}
	return nil
}

// Boot runs the container and seals the sandbox, unless BootFails says it stops first.
func (d *Docker) Boot(ctx context.Context, container string, output func(string)) (bool, string, error) {
	d.record("boot " + container)
	output("ng-boot: applying the firewall")
	if d.BootHangs {
		<-ctx.Done()
		return false, "ng-boot: applying the firewall", ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	if d.BootFails != "" {
		output(d.BootFails)
		d.Container = ng.ContainerStopped
		return false, d.BootFails, nil
	}
	output("ng-boot: the sandbox is sealed")
	d.Container, d.Started = ng.ContainerRunning, d.Started.Add(time.Minute)
	return true, "ng-boot: the sandbox is sealed", nil
}

// StopContainer stops the container, and with it the harness.
func (d *Docker) StopContainer(_ context.Context, container string) error {
	d.record("stop " + container)
	d.Container, d.Runs = ng.ContainerStopped, false
	return nil
}

// RemoveContainer makes the container missing.
func (d *Docker) RemoveContainer(_ context.Context, container string) error {
	d.record("remove " + container)
	if d.RemoveErr != nil {
		return d.RemoveErr
	}
	d.Container, d.Labels, d.Status, d.CameUp, d.Runs, d.TicketStarted = ng.ContainerMissing, nil, "", false, false, false
	return nil
}

// CloneRepo returns CloneErr, or waits until it is given up on when CloneHangs.
func (d *Docker) CloneRepo(ctx context.Context, container string, clone ng.Clone, output func(string)) error {
	d.record("clone-repo " + container + " " + clone.Dir + " " + clone.Repo.Name)
	if d.CloneHangs {
		<-ctx.Done()
		return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	output("ng-clone: fetching")
	return d.CloneErr
}

// SetGitIdentity records the name and email the agent commits with.
func (d *Docker) SetGitIdentity(_ context.Context, container string, identity ng.GitIdentity) error {
	d.record("set-git-identity " + container + " " + identity.String())
	return d.IdentityErr
}

// WriteHome keeps the files, unless WriteErr says it cannot.
func (d *Docker) WriteHome(_ context.Context, container, dir string, files []ng.AgentFile) error {
	d.record("write-home " + container + " " + dir)
	if d.WriteErr != nil {
		return d.WriteErr
	}
	d.Files = files
	return nil
}

// StartHarness runs the harness, which then does what Harness says. The call names each variable of its env as NAME=value, in order, before the command.
func (d *Docker) StartHarness(_ context.Context, container string, run ng.HarnessRun) error {
	call := []string{"start-harness", container, run.Dir}
	for _, name := range slices.Sorted(maps.Keys(run.Env)) {
		call = append(call, name+"="+run.Env[name])
	}
	d.record(strings.Join(append(call, run.Command...), " "))
	switch d.Harness {
	case BecomesReady:
		d.Status, d.Runs = string(ng.HarnessReady), true
	case HangsUnready:
		d.Runs = true
	case Quits:
		d.Runs, d.Container = false, ng.ContainerStopped
	}
	return nil
}

// HarnessRuns reports Runs, or RunsErr.
func (d *Docker) HarnessRuns(context.Context, string) (bool, error) { return d.Runs, d.RunsErr }

// AgentStatus reports Status and TicketStarted.
func (d *Docker) AgentStatus(ctx context.Context, _ string) (ng.AgentStatus, error) {
	return ng.AgentStatus{Harness: d.Status, CameUp: d.CameUp, TicketStarted: d.TicketStarted}, ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

// Activity reports the container's Activities, or its ActivityErrs, or hangs.
func (d *Docker) Activity(ctx context.Context, container string) (ng.Activity, error) {
	if container == d.ActivityHangs {
		<-ctx.Done()
		return ng.Activity{}, fmt.Errorf("read what %s is doing: %w", container, ctx.Err())
	}
	return d.Activities[container], d.ActivityErrs[container]
}

// MarkTicketStarted sets TicketStarted, unless MarkErr fails it or ctx is cancelled, as docker dies with it.
func (d *Docker) MarkTicketStarted(ctx context.Context, container string) error {
	d.record("mark-ticket-started " + container)
	if d.MarkErr != nil {
		return d.MarkErr
	}
	if d.MarkHangs {
		<-ctx.Done()
	}
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	d.TicketStarted = true
	return nil
}

// ClearStatus empties Status, and sets CameUp for a harness that came up before.
func (d *Docker) ClearStatus(_ context.Context, container string, cameUp bool) error {
	d.record("clear-status " + container)
	d.Status, d.CameUp = "", d.CameUp || cameUp
	return nil
}

// Screen returns Shown or ScreenErr, and records whether it was asked for joined lines in ScreenJoined.
func (d *Docker) Screen(_ context.Context, _ string, look ng.ScreenLook) (string, error) {
	d.ScreenJoined = look.Joined
	return d.Shown, d.ScreenErr
}

// CheckLogin returns LoginErr, or the provider's reply in Replies, and a login accepted when it has none.
func (d *Docker) CheckLogin(_ context.Context, container string, provider ng.Provider) (ng.LoginReply, error) {
	d.record("check-login " + container + " " + provider.ID)
	if d.LoginErr != nil {
		return ng.LoginReply{}, d.LoginErr
	}
	if reply, found := d.Replies[provider.ID]; found {
		return reply, nil
	}
	return ng.LoginReply{Status: 200}, nil
}

// Attach returns AttachErr once the user detaches, and stops the container first when QuitsWhileAttached.
func (d *Docker) Attach(_ context.Context, container string) error {
	d.record("attach " + container)
	if d.QuitsWhileAttached {
		d.Runs, d.Container = false, ng.ContainerStopped
	}
	return d.AttachErr
}

// Settings is a settings file that holds Held.
type Settings struct {
	Held ng.AgentSettings
}

// Agents returns Held.
func (s Settings) Agents(context.Context) (ng.AgentSettings, error) { return s.Held, nil }

// AddedSettings is a settings file at /home/dev/.config/ng/config.toml that adds the fake harness as the default, and lists Monorepo.
func AddedSettings() Settings {
	return Settings{Held: ng.AgentSettings{
		File: ng.ConfigFile{
			Path: "/home/dev/.config/ng/config.toml", Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake", Repos: []ng.Repo{Monorepo()},
		},
		Harness:    map[string]ng.HarnessSettings{"fake": {DefaultModel: "small"}},
		Memory:     "4g",
		PIDs:       1024,
		Ready:      120 * time.Second,
		MaxWorkers: 6,
	}}
}

// Kind is the files of one kind: its prompt on this Mac and the one built into ng, and its agent.toml and Dockerfile on this Mac. An empty one is none.
type Kind struct {
	Prompt        string
	BuiltInPrompt string
	Settings      string
	Dockerfile    string
}

// BadSettings is an agent.toml CheckKindSettings refuses.
const BadSettings = "nope = true\n"

// Kinds maps each kind to its files.
type Kinds map[string]Kind

// KindNames is each kind, in order.
func (k Kinds) KindNames(context.Context) ([]string, error) {
	return slices.Sorted(maps.Keys(k)), nil
}

// KindFile returns the kind's file on this Mac, in its agents folder.
func (k Kinds) KindFile(_ context.Context, kind, name string) (ng.KindFile, bool, error) {
	text := map[string]string{ng.PromptName: k[kind].Prompt, ng.KindSettingsName: k[kind].Settings, ng.Dockerfile: k[kind].Dockerfile}[name]
	return ng.KindFile{Level: ng.KindOnMac, Path: "/home/dev/.config/ng/agents/" + kind + "/" + name, Text: text}, text != "", nil
}

// KindFolder returns the kind's files on this Mac.
func (k Kinds) KindFolder(ctx context.Context, kind string) (map[string]ng.ImageFile, error) {
	files := map[string]ng.ImageFile{}
	for _, name := range ng.KindFileNames() {
		file, found, err := k.KindFile(ctx, kind, name)
		if err != nil {
			return nil, err
		}
		if found {
			files[name] = ng.ImageFile{Text: file.Text}
		}
	}
	return files, nil
}

// BuiltInKindFile returns the kind's prompt built into ng.
func (k Kinds) BuiltInKindFile(kind, name string) (ng.KindFile, bool, error) {
	text := k[kind].BuiltInPrompt
	return ng.KindFile{Level: ng.KindBuiltIn, Path: kind + "/" + name, Text: text}, name == ng.PromptName && text != "", nil
}

// CheckKindSettings refuses BadSettings.
func (k Kinds) CheckKindSettings(file ng.KindFile) error {
	if file.Text == BadSettings {
		return errors.New(file.Where() + ": ng does not know the key nope")
	}
	return nil
}

// Keychain maps each account to its login.
type Keychain map[string]string

// Get returns the account's login.
func (k Keychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	login, stored := k[account]
	return ng.NewSecret(login), stored, nil
}

// Locks is the agents' locks, one of which another ng may hold.
type Locks struct {
	// Held is the target another ng holds.
	Held     string
	Released int
	// Starting is the workers whose starts another ng holds.
	Starting []string
	// Reserved is the workers whose starts are held now.
	Reserved []string
	// Reservations is how many starts were ever held.
	Reservations int
}

// Take takes the lock unless it is Held.
func (l *Locks) Take(_ context.Context, target string) (io.Closer, bool, error) {
	if target == l.Held {
		return nil, false, nil
	}
	return ngtest.Closer(func() { l.Released++ }), true, nil
}

// ReserveWorker hands count Starting.
func (l *Locks) ReserveWorker(_ context.Context, target string, count func([]string) error) (io.Closer, error) {
	if err := count(l.Starting); err != nil {
		return nil, err
	}
	l.Reserved = append(l.Reserved, target)
	l.Reservations++
	return ngtest.Closer(func() {
		l.Reserved = slices.DeleteFunc(l.Reserved, func(held string) bool { return held == target })
	}), nil
}

// StartsHeld is Starting.
func (l *Locks) StartsHeld(context.Context) ([]string, error) { return l.Starting, nil }

// UserStops is the record of which agents the user stopped, by name.
type UserStops struct {
	Kept map[string]ng.UserStop
	// ReadErr and WriteErr are what reading a record, and saving or forgetting one, fail with.
	ReadErr, WriteErr error
}

// UserStop returns what is kept, or ReadErr.
func (u *UserStops) UserStop(_ context.Context, target string) (*ng.UserStop, error) {
	stop, kept := u.Kept[target]
	if !kept || u.ReadErr != nil {
		return nil, u.ReadErr
	}
	return &stop, nil
}

// SaveUserStop keeps the record, or fails with WriteErr.
func (u *UserStops) SaveUserStop(_ context.Context, target string, stop ng.UserStop) error {
	if u.WriteErr != nil {
		return u.WriteErr
	}
	if u.Kept == nil {
		u.Kept = map[string]ng.UserStop{}
	}
	u.Kept[target] = stop
	return nil
}

// ForgetUserStop drops the record, or fails with WriteErr.
func (u *UserStops) ForgetUserStop(_ context.Context, target string) error {
	if u.WriteErr != nil {
		return u.WriteErr
	}
	delete(u.Kept, target)
	return nil
}

// Base is a fake ng-base.
func Base() ng.Image {
	return ng.Image{Repository: ng.BaseRepository, Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM scratch\n"}}}
}

// Tracker is the repos' mirrors, the tracker files and the trackers' scripts, as a start on a ticket sees them.
// Each call that reaches git or a script is recorded in Calls.
type Tracker struct {
	// Origins is the address each mirror, by its directory, was made from. A directory not in it holds nothing.
	Origins map[string]string
	// InRepos is the tracker files of each repo's mirror, by the repo's name, and OnMac those on this Mac.
	InRepos map[string][]ng.TrackerFile
	OnMac   []ng.TrackerFile
	// RepoFiles is the files of each mirror, by its directory, that a read of anything but its tracker files finds.
	RepoFiles map[string][]ng.RepoFile
	// Unread is the links and the files too large in each mirror, by its directory, which a read that matches one names.
	Unread map[string]ng.FilesRead
	// AppsErr is what reading a mirror's app.toml files fails with.
	AppsErr error
	// FetchErr, FilesErr, RepoFilesErr, FolderErr, GetErr and StartErr are what fetching a mirror, reading the tracker files on this Mac,
	// reading RepoFiles by name or by folder, get and start fail with.
	FetchErr     error
	FilesErr     error
	RepoFilesErr error
	FolderErr    error
	GetErr       error
	StartErr     error
	// Tree is what children says is under every ticket, and ChildrenErr what it fails with.
	Tree        []ng.TicketChild
	ChildrenErr error
	// Seeds is the files of the trackers ng ships, as found on this Mac, and SeedsErr what finding them fails with.
	Seeds    []ng.ShippedFile
	SeedsErr error
	// Details is what get says of every ticket.
	Details ng.TicketDetails
	// GitIdentity is the name and email of this Mac's global git config.
	GitIdentity ng.GitIdentity
	// IdentityErr is what reading GitIdentity fails with.
	IdentityErr error
	// OnCall is told each call as it is recorded, so a test can cancel a start part way.
	OnCall func(call string)
	// LockErr is what taking a mirror's lock fails with. Held is the repo whose lock is held now, and FetchedHeld the repo held at each fetch, empty for none.
	LockErr     error
	Held        string
	FetchedHeld []string
	Calls       []string
}

// MirrorsDir is where the tests keep the mirrors.
const MirrorsDir = "/home/dev/.cache/ng/repos"

// Monorepo is the repo AddedSettings lists, which holds every ticket's code.
func Monorepo() ng.Repo {
	return ng.Repo{URL: "https://github.com/northgain/monorepo", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
}

// TicketTracker is a Tracker that defines the prefix api on this Mac, with Monorepo mirrored, and puts every ticket in Monorepo.
func TicketTracker() *Tracker {
	return &Tracker{
		OnMac:       []ng.TrackerFile{APIFile()},
		Origins:     map[string]string{Monorepo().Mirror(MirrorsDir): Monorepo().URL},
		Details:     ng.TicketDetails{Title: "Fix it", Repo: Monorepo()},
		GitIdentity: Identity(),
	}
}

// APIFile is a tracker settings file on this Mac that defines the prefix api for the fake tracker.
func APIFile() ng.TrackerFile {
	return ng.TrackerFile{Tracker: "fake", Path: "/home/dev/.config/ng/trackers/fake/api.toml", Level: ng.TrackerOnMac, Prefix: "api", Settings: []byte("prefix = \"api\"\n")}
}

func (t *Tracker) record(call string) {
	t.Calls = append(t.Calls, call)
	if t.OnCall != nil {
		t.OnCall(call)
	}
}

// Identity is the name and email TicketTracker gives this Mac's global git config.
func Identity() ng.GitIdentity {
	return ng.GitIdentity{Name: "Dev", Email: "dev@example.com"}
}

// Identity reports GitIdentity, or IdentityErr.
func (t *Tracker) Identity(context.Context) (ng.GitIdentity, error) {
	return t.GitIdentity, t.IdentityErr
}

// MirrorOrigin reports the mirror at dir by Origins.
func (t *Tracker) MirrorOrigin(_ context.Context, dir string) (string, bool, error) {
	origin, occupied := t.Origins[dir]
	return origin, occupied, nil
}

// TakeMirror takes the lock of repo, unless LockErr says it cannot.
func (t *Tracker) TakeMirror(_ context.Context, repo ng.Repo) (io.Closer, error) {
	if t.LockErr != nil {
		return nil, t.LockErr
	}
	t.Held = repo.Name
	return ngtest.Closer(func() { t.Held = "" }), nil
}

// Fetch returns FetchErr.
func (t *Tracker) Fetch(_ context.Context, dir string) error {
	t.record("fetch " + dir)
	t.FetchedHeld = append(t.FetchedHeld, t.Held)
	return t.FetchErr
}

// ReadFiles reads the tracker files as one file, which names the mirror, so RepoTrackerFiles can tell it was read.
// Any other pathspecs read the files of RepoFiles they match.
func (t *Tracker) ReadFiles(_ context.Context, dir string, pathspecs ...string) (ng.FilesRead, error) {
	missed := func(path string) bool {
		return !slices.ContainsFunc(pathspecs, func(spec string) bool { return matches(spec, path) })
	}
	read := ng.FilesRead{
		Files:    slices.DeleteFunc(slices.Clone(t.RepoFiles[dir]), func(file ng.RepoFile) bool { return missed(file.Path) }),
		NotFiles: slices.DeleteFunc(slices.Clone(t.Unread[dir].NotFiles), missed),
		TooLarge: slices.DeleteFunc(slices.Clone(t.Unread[dir].TooLarge), missed),
	}
	if slices.Equal(pathspecs, []string{ng.TrackerPathspec}) {
		t.record("read " + dir)
		read.Files = []ng.RepoFile{{Path: dir}}
		return read, nil
	}
	t.record("read " + dir + " " + strings.Join(pathspecs, " "))
	failed := t.RepoFilesErr
	if slices.Equal(pathspecs, []string{ng.AppPathspec}) {
		failed = t.AppsErr
	}
	if failed != nil {
		return ng.FilesRead{}, failed
	}
	return read, nil
}

// matches reports whether git would match path with pathspec, one of those a start reads with.
func matches(pathspec, path string) bool {
	switch pathspec {
	case ng.TrackerPathspec:
		_, inTrackers, ok := strings.Cut("/"+path, "/"+ng.NgFolder+"/"+ng.TrackersDir+"/")
		return ok && strings.Count(inTrackers, "/") == 1 && strings.HasSuffix(inTrackers, ".toml")
	case ng.AppPathspec:
		return strings.HasSuffix("/"+path, "/"+ng.NgFolder+"/"+ng.AppSettingsName)
	}
	return pathspec == ng.LiteralPathspec(path) || strings.HasPrefix(ng.LiteralPathspec(path), pathspec+"/")
}

// Apps is the services each app.toml maps, by the file as ng names it to the user. Any other app.toml is one ng cannot use.
type Apps map[string]ng.ServiceMappings

// AppServices is what the app.toml maps, or an error when Apps does not hold it.
func (a Apps) AppServices(repo ng.Repo, file ng.RepoFile) (ng.ServiceMappings, error) {
	services, ok := a[repo.FileWhere(file.Path)]
	if !ok {
		return nil, errors.New("not an app.toml ng can use")
	}
	return services, nil
}

// ReadFolder reads the files of RepoFiles under folder, or returns FolderErr.
func (t *Tracker) ReadFolder(_ context.Context, dir, folder string) (map[string]ng.ImageFile, error) {
	t.record("read-folder " + dir + " " + folder)
	if t.FolderErr != nil {
		return nil, t.FolderErr
	}
	files := map[string]ng.ImageFile{}
	for _, file := range t.RepoFiles[dir] {
		if name, under := strings.CutPrefix(file.Path, folder); under {
			files[name] = ng.ImageFile{Text: string(file.Data)}
		}
	}
	return files, nil
}

// RepoTrackerFiles is the repo's InRepos, once its mirror was read.
func (t *Tracker) RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error) {
	if len(files) == 0 {
		return nil, nil
	}
	return slices.Clone(t.InRepos[repo.Name]), nil
}

// TrackerFiles is OnMac, or FilesErr.
func (t *Tracker) TrackerFiles(context.Context) ([]ng.TrackerFile, error) {
	return slices.Clone(t.OnMac), t.FilesErr
}

// Get returns Details, or GetErr.
func (t *Tracker) Get(_ context.Context, file ng.TrackerFile, ticket ng.Ticket) (ng.TicketDetails, error) {
	t.record("get " + file.Tracker + " " + ticket.String())
	if t.GetErr != nil {
		return ng.TicketDetails{}, t.GetErr
	}
	return t.Details, nil
}

// Tokens is the gh tokens of this Mac, each host's the same fake one. Each read is recorded in Calls.
type Tokens struct {
	// Err is what reading a token fails with.
	Err   error
	Calls []string
}

// Token is a fake gh token, or Err.
func (t *Tokens) Token(_ context.Context, host string) (ng.Secret, error) {
	t.Calls = append(t.Calls, "token "+host)
	if t.Err != nil {
		return ng.Secret{}, t.Err
	}
	return ng.NewSecret("gho_fake"), nil
}

// Children returns Tree, or ChildrenErr.
func (t *Tracker) Children(_ context.Context, file ng.TrackerFile, ticket ng.Ticket) ([]ng.TicketChild, error) {
	t.record("children " + file.Tracker + " " + ticket.String())
	return slices.Clone(t.Tree), t.ChildrenErr
}

// Start returns StartErr.
func (t *Tracker) Start(_ context.Context, file ng.TrackerFile, ticket ng.Ticket) error {
	t.record("start " + file.Tracker + " " + ticket.String())
	return t.StartErr
}

// Find is the files of the trackers ng ships, as Seeds holds them, unless SeedsErr says they cannot be read.
func (t *Tracker) Find(context.Context) ([]ng.ShippedFile, error) {
	return t.Seeds, t.SeedsErr
}

// OutdatedSeed is the fake tracker's script as ng ships it, one an older ng installed on this Mac and the user never edited.
func OutdatedSeed() []ng.ShippedFile {
	return []ng.ShippedFile{{Name: "fake/ng-tracker", Path: "/home/dev/.config/ng/trackers/fake/ng-tracker", State: ng.ShippedOutdated}}
}

// Clipboard is the Mac's clipboard, holding Picture, a PNG, when it is not empty.
type Clipboard struct {
	Picture    []byte
	PictureErr error
	SetErr     error
	// Copied is each text put on it.
	Copied []string
}

// ReadPicture returns Picture, and whether there is one, unless PictureErr says it cannot.
func (c *Clipboard) ReadPicture(context.Context) ([]byte, bool, error) {
	return c.Picture, c.Picture != nil, c.PictureErr
}

// SetText keeps text in Copied, unless SetErr says it cannot.
func (c *Clipboard) SetText(_ context.Context, text string) error {
	if c.SetErr != nil {
		return c.SetErr
	}
	c.Copied = append(c.Copied, text)
	return nil
}

// Mac is the files on this Mac by their paths: plain files with what they hold, folders and links.
type Mac struct {
	Files   map[string]string
	Folders []string
	Links   []string
	// FindErr is what looking for any path fails with.
	FindErr error
}

// Find describes what Mac holds at path.
func (m Mac) Find(_ context.Context, path string) (ng.MacFile, bool, error) {
	content, isFile := m.Files[path]
	switch {
	case m.FindErr != nil:
		return ng.MacFile{}, false, m.FindErr
	case isFile:
		return ng.MacFile{Path: path, Size: int64(len(content))}, true, nil
	case slices.Contains(m.Folders, path):
		return ng.MacFile{Path: path, Mode: fs.ModeDir}, true, nil
	case slices.Contains(m.Links, path):
		return ng.MacFile{Path: path, Mode: fs.ModeSymlink}, true, nil
	}
	return ng.MacFile{}, false, nil
}

// Read returns a plain file's content, unless it is over most bytes.
func (m Mac) Read(_ context.Context, path string, most int64) (string, error) {
	content, isFile := m.Files[path]
	switch {
	case !isFile:
		return "", fmt.Errorf("read %s: %w", path, fs.ErrNotExist)
	case int64(len(content)) > most:
		return "", fmt.Errorf("read %s: it is over %d bytes", path, most)
	}
	return content, nil
}

// Read returns what Printed holds for the read's folder, or ReadErr.
func (d *Docker) Read(_ context.Context, spec ng.ReadSpec) (string, error) {
	d.record("read " + spec.Container + " " + spec.Dir)
	d.Reads = append(d.Reads, spec)
	if d.ReadErr != nil {
		return "", d.ReadErr
	}
	return d.Printed[spec.Dir], nil
}

// CloneHead is what Heads holds.
func (d *Docker) CloneHead(_ context.Context, container, dir string) (ng.CloneHead, error) {
	head, found := d.Heads[container+":"+dir]
	if !found {
		return ng.CloneHead{}, fmt.Errorf("no such clone: %s:%s", container, dir)
	}
	return head, nil
}

// CreateReader makes the reader there, its read remembered.
func (d *Docker) CreateReader(_ context.Context, spec ng.ReaderSpec) error {
	d.record("create-reader " + spec.Name + " from " + spec.Image)
	d.ReadersThere = append(d.ReadersThere, ng.Reader{Name: spec.Name})
	d.readerSpecs = append(d.readerSpecs, spec)
	return nil
}

// CopyIn stops where CutAt says, or fails with CopyErr.
func (d *Docker) CopyIn(_ context.Context, spec ng.CopySpec) (ng.Copied, error) {
	d.record("copy-in " + spec.Folder + " " + strings.Join(spec.Keep, ","))
	return ng.Copied{CutAt: d.CutAt}, d.CopyErr
}

// RunReader returns what Printed holds for the folder of the reader's read, or ReaderReadErr.
func (d *Docker) RunReader(_ context.Context, name string) (string, error) {
	d.record("run-reader " + name)
	if d.ReaderReadErr != nil {
		return "", d.ReaderReadErr
	}
	for _, spec := range d.readerSpecs {
		if spec.Name == name {
			return d.Printed[spec.Dir], nil
		}
	}
	return "", fmt.Errorf("agenttest: no reader named %s", name)
}

// RemoveReader removes the reader, unless RemoveReaderErr says it cannot.
func (d *Docker) RemoveReader(_ context.Context, name string) error {
	d.record("remove-reader " + name)
	if d.RemoveReaderErr != nil {
		return d.RemoveReaderErr
	}
	d.ReadersThere = slices.DeleteFunc(d.ReadersThere, func(r ng.Reader) bool { return r.Name == name })
	return nil
}

// Readers is every reader there, counted in ReaderLists.
func (d *Docker) Readers(context.Context, map[string]string) ([]ng.Reader, error) {
	d.ReaderLists++
	return slices.Clone(d.ReadersThere), nil
}

// ImageOf is the image every agent container of the fake is made from.
func (d *Docker) ImageOf(_ context.Context, container string) (string, error) {
	d.record("image-of " + container)
	return FakeImage, nil
}

// GivenSecrets is the value in Env of each of names, which no one can read once the container is gone.
func (d *Docker) GivenSecrets(_ context.Context, container string, names []string) ([]ng.Secret, error) {
	if d.Container == ng.ContainerMissing {
		return nil, fmt.Errorf("no such container: %s", container)
	}
	var secrets []ng.Secret
	for _, name := range names {
		if value, found := d.Env[name]; found {
			secrets = append(secrets, ng.NewSecret(value))
		}
	}
	return secrets, nil
}

// LostArchive is what the read of what a removal loses prints for one repo, whose parts not in files are empty, with a sum of them all.
func LostArchive(files map[string]string) string {
	parts := map[string]string{"files": "", "stashes": "", "commits": "", "sum": fmt.Sprint(files)}
	maps.Copy(parts, files)
	return DiffArchive(parts)
}

// DiffArchive is what the diff read prints for one repo, each file named as the read names it, such as commits or untracked.
func DiffArchive(files map[string]string) string {
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		header := &tar.Header{Typeflag: tar.TypeReg, Name: "./" + name, Size: int64(len(files[name])), Mode: 0o600}
		if err := writer.WriteHeader(header); err != nil {
			panic(fmt.Sprintf("agenttest: archive %s: %v", name, err))
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			panic(fmt.Sprintf("agenttest: archive %s: %v", name, err))
		}
	}
	if err := writer.Close(); err != nil {
		panic(fmt.Sprintf("agenttest: archive: %v", err))
	}
	return archive.String()
}

// Teams is a Docker that lists Scratch, which owner has unless it is empty, and orchestrators, all running and known to the hub.
func Teams(owner string, orchestrators ...string) *Docker {
	worker := Joined(Scratch())
	docker := &Docker{}
	if owner != "" {
		docker.HubOwned = []ng.HubWorker{{HubAgent: worker.HubAgent(), Orchestrator: owner}}
	}
	agents := []ng.Agent{worker}
	for _, target := range orchestrators {
		agents = append(agents, Joined(ng.Agent{Target: target, Kind: ng.OrchestratorKind, Harness: "fake"}))
	}
	for _, a := range agents {
		docker.Listed = append(docker.Listed, ng.AgentContainer{Name: a.Container(), Labels: a.Labels(), State: ng.ContainerRunning})
		docker.HubKnows = append(docker.HubKnows, a.HubAgent())
	}
	return docker
}

// LeadsWorker is a Docker holding scratch, running and ready, as Lead's worker on agenttest.Hub, which knows both.
func LeadsWorker() *Docker {
	worker := Joined(Scratch())
	docker := Ready(worker)
	docker.HubKnows, docker.Started = KnownTo(worker), StoppedAt()
	docker.Standing = ng.RequestStanding{Stands: true, Owner: Lead, WorkerToken: worker.HubToken}
	return &docker
}

// StoppedAt is when the user stops an agent in the tests.
func StoppedAt() time.Time { return time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC) }
