package ng

import (
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	agentName   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	issueNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
	// buildHubName is what a build of ng names its own hub, by the hash of its image.
	buildHubName = regexp.MustCompile(`^` + hubWord + `-[0-9a-f]{16}$`)
	modelName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]{0,127}$`)
)

const (
	// AgentUser is the user every agent runs as, in its container.
	AgentUser = "agent"
	// HarnessSession is the tmux session the harness runs in.
	HarnessSession = "agent"
	// BackToLive is what a terminal sends an agent's session to leave its history for what the harness shows now. No key sends it.
	BackToLive = "\x1b[9143~"
	// ToHarnessCtrlB is ctrl-b as a terminal sends it for the harness: tmux takes one alone for itself, and the key after it as a command.
	ToHarnessCtrlB = "\x02\x02"
	// LeaveKey leaves a live session on the screen, and is Docker's name for the key too.
	LeaveKey = "ctrl-]"
	// LeaveKeySent is what a terminal sends for LeaveKey.
	LeaveKeySent = "\x1d"
)

// The labels on an agent's container. They are the only record of the agent.
const (
	labelOwned   = "ng"
	labelAgent   = "ng.agent"
	labelKind    = "ng.kind"
	labelHarness = "ng.harness"
	labelModel   = "ng.model"
	labelTicket  = "ng.ticket"
	labelRepo    = "ng.repo"
	labelTitle   = "ng.title"
	labelMain    = "ng.main"
	// labelJoins names the hub an agent was made to reach, and labelHubTokenHash the hash of its token there.
	labelJoins        = "ng.joins"
	labelHubTokenHash = "ng.hub-token-hash"
	labelStashKey     = "ng.stash-key"
	// labelRequest is the key of the request that made an agent, so one carried out again knows its own worker.
	labelRequest = "ng.request"

	owned    = "1"
	onTicket = "1"
)

// IsAgentTarget reports whether target can name an agent: an issue number, or a name ng does not keep for itself.
func IsAgentTarget(target string) bool {
	return issueNumber.MatchString(target) || (agentName.MatchString(target) && !reserved(target))
}

// reserved reports whether name would give an agent's container the name of one ng runs for itself.
func reserved(name string) bool {
	switch name {
	case "base", hubWord, "postgres", "proxy", "redis":
		return true
	}
	return buildHubName.MatchString(name)
}

// IsAgentKind reports whether kind has the shape of a kind, which names a folder of the user's config.
func IsAgentKind(kind string) bool {
	return agentName.MatchString(kind)
}

// IsModel reports whether model can be handed to a harness as an argument. No model is the harness's own default.
func IsModel(model string) bool {
	return model == "" || modelName.MatchString(model)
}

// WorkerKind is the kind of agent that ng suggests starting, and that the screen lists by repo.
const WorkerKind = "worker"

// OrchestratorKind is the kind of agent that runs a group of workers, built into ng as the worker is, and listed in a panel of its own.
const OrchestratorKind = "orchestrator"

// KindChoices is kinds with the worker first, then the others in alphabetical order.
func KindChoices(kinds []string) []string {
	return slices.SortedFunc(slices.Values(kinds), func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == WorkerKind:
			return -1
		case b == WorkerKind:
			return 1
		}
		return strings.Compare(a, b)
	})
}

// Agent is one harness in its own container. Target alone tells agents apart, whatever their kind.
type Agent struct {
	Target  string `json:"agent"`
	Kind    string `json:"kind"`
	Harness string `json:"harness"`
	// Model is passed to the harness as it is. Empty means the harness's own default.
	Model string `json:"model"`
	// OnTicket means the agent was started on a ticket, which its target names, and not on a name.
	OnTicket bool `json:"-"`
	// TicketTitle is its ticket's title as the tracker gave it when the agent was made, made safe. It is empty for an agent on a name, and for one made before agents kept it.
	TicketTitle string `json:"-"`
	// Repos are the repos the agent clones, each on its default branch, its main repo first: its ticket's or the one picked. It is empty for one that clones none.
	Repos []Repo `json:"-"`
	// MainPicked means the user picked the first of Repos as the agent's main repo. A ticket's repo is its main repo whatever MainPicked says.
	MainPicked bool `json:"-"`
	// Hub is the container of the hub the agent was made to reach, and HubToken the hash of its token there. Both are empty for one made before ng had a hub.
	Hub      string    `json:"-"`
	HubToken TokenHash `json:"-"`
	// StashKey is the key ng bound to the harness's stash when the agent was made. It is empty for a harness with no safe stash, and for an agent made before ng bound one.
	StashKey Key `json:"-"`
	// Request is the key of the orchestrator's request that made the agent, and is empty for one the user made.
	Request string `json:"-"`
}

// Ticket is the ticket the agent was started on, and reports false for an agent started on a name.
func (a Agent) Ticket() (Ticket, bool) {
	if !a.OnTicket {
		return Ticket{}, false
	}
	return ParseTicket(a.Target)
}

// AgentNetwork is the network services run on today, and agents made before each hub had a network of its own.
const AgentNetwork = "ng"

// Container names the agent's container.
func (a Agent) Container() string {
	return "ng-" + a.Target
}

// Named is how the agent is named to the user: its kind, then its target, or its target alone when its kind is not known.
func (a Agent) Named() string {
	if a.Kind == "" {
		return a.Target
	}
	return a.Kind + " " + a.Target
}

// StartCommand starts the agent, or starts it again on the conversation it had.
func (a Agent) StartCommand() string {
	if a.Kind == "" {
		return "ng start " + a.Target
	}
	return "ng start " + a.Kind + " " + a.Target
}

// NotRunning says the agent's harness does not run, with the command that starts it again on its conversation.
func (a Agent) NotRunning(summary, detail string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Reason: ReasonNotRunning, Summary: summary, Detail: detail, Fix: a.StartCommand()}
}

// AttachRefused is why no one can attach to the agent from state, with what to do about it.
// It is nil when the state does not rule an attach out: in a container that runs, the harness may still not.
func (a Agent) AttachRefused(state AgentState) *Diagnostic {
	switch {
	case state.runs():
		return nil
	case state == AgentStarting:
		return &Diagnostic{Severity: SeverityError, Reason: ReasonUnusable, Summary: a.Named() + " is still starting", Detail: "its start has not finished"}
	case state.Down():
		stopped := a.NotRunning(a.Named()+" is "+string(state), "its container does not run")
		return &stopped
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  a.Named() + " cannot be attached to from where its container stands",
		Detail:   "its container is " + string(state),
	}
}

// TellAgain says the next start tells the agent's tracker work has begun, for when this one could not.
func (a Agent) TellAgain() string {
	return a.StartCommand() + " tells it again"
}

// AttachCommand puts the terminal on the agent's harness.
func (a Agent) AttachCommand() string {
	return "ng attach " + a.Target
}

// RemoveCommand removes the agent and its container.
func (a Agent) RemoveCommand() string {
	return "ng rm " + a.Target
}

// StopCommand stops the agent and keeps its container.
func (a Agent) StopCommand() string {
	return "ng stop " + a.Target
}

// SaysToStart is whether problem says only that this agent does not run, so starting it is the whole fix.
func (a Agent) SaysToStart(problem Diagnostic) bool {
	return problem.Reason == ReasonNotRunning && problem.Fix == a.StartCommand()
}

// SaysToTellAgain is whether problem's fix is that the next start of this agent tells its tracker, as TellAgain words it.
func (a Agent) SaysToTellAgain(problem Diagnostic) bool {
	return problem.Fix == a.TellAgain()
}

// EndCancelled says a stop or a removal was cancelled before it ended, so the agent may stand as it was, with the command that finishes it.
func (a Agent) EndCancelled(ending EndAction) Diagnostic {
	switch ending {
	case StopContainer:
		return cancelled("The stop of "+a.Named()+" was cancelled, so it may still run", a.StopCommand())
	case RemoveContainer:
		return cancelled("The removal of "+a.Named()+" was cancelled, so its container may still be there", a.RemoveCommand())
	}
	return cancelled(string(ending)+" of "+a.Named()+" was cancelled", "")
}

func cancelled(summary, fix string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Reason: ReasonCheckFailed, Summary: summary, Detail: "ng ended before it did", Fix: fix}
}

// Ended says what a stop or a removal that was neither refused nor declined did. ending is the action that stops or removes,
// found means the agent had a container, and applied is what the run did to it.
func (a Agent) Ended(ending EndAction, found bool, applied []EndAction) string {
	words := endWords{verb: string(ending), done: string(ending), did: string(ending)}
	switch ending {
	case StopContainer:
		words = stopWords()
	case RemoveContainer:
		words = endWords{verb: "remove", done: "removed", did: "Removed"}
	}
	if slices.Contains(applied, RevokeHubToken) {
		words.also = " and revoked its token for the hub"
	}
	said := words.say(a.Named(), "agent", found, slices.Contains(applied, ending))
	if ending == StopContainer && slices.Contains(applied, RecordUserStop) && !slices.Contains(applied, StopContainer) {
		said += " An orchestrator it belongs to may not start it until you agree."
	}
	return said
}

// Started says what a start or a restart that did not fail did to the agent, given what it applied.
func (a Agent) Started(applied []StartAction) string {
	return startWords(a.Named(), slices.Contains(applied, StopFirst), slices.Contains(applied, WaitForReady))
}

// startWords words a start or a restart of an agent or a service that did not fail.
func startWords(named string, restarted, started bool) string {
	switch {
	case restarted:
		return "Restarted " + named + "."
	case started:
		return "Started " + named + "."
	}
	return named + " is already running."
}

// endWords are how a stop or a removal is worded: what it does, what it leaves, and what it did, with also for what else it did.
type endWords struct {
	verb, done, did, also string
}

// stopWords word a stop, an agent's or a service's.
func stopWords() endWords {
	return endWords{verb: "stop", done: "stopped", did: "Stopped"}
}

// say words a stop or a removal of named that was neither refused nor declined. what is its kind, as in "agent".
func (w endWords) say(named, what string, found, changed bool) string {
	switch {
	case !found:
		return "No " + what + " is named " + named + ", so there is nothing to " + w.verb + "."
	case !changed:
		return named + " is already " + w.done + "."
	}
	return w.did + " " + named + w.also + "."
}

// Warning is what the user is told before a change that may cost them something, then the question they answer.
type Warning struct {
	Lines    []string
	Question string
}

// RemoveWarning warns of what removing the agent loses, naming its lost work in at most room lines. stopInstead is how the user stops it, in the words of where they are asked,
// and is said only of an agent that runs, since a stopped one already keeps everything.
func (a Agent) RemoveWarning(running bool, stopInstead string, lost Lost, room int) Warning {
	var lines []string
	if running {
		lines = append(lines, a.Named()+" is still running.")
	}
	lines = append(lines, lost.warning(len(a.Clones()) > 0, room)...)
	if running {
		lines = append(lines, "To pause it and keep everything, "+stopInstead+" instead.")
	}
	return Warning{Lines: lines, Question: "Remove " + a.Named() + "?"}
}

// Labels are what the agent's container carries.
func (a Agent) Labels() map[string]string {
	labels := ImageLabels()
	labels[labelAgent] = a.Target
	labels[labelKind] = a.Kind
	labels[labelHarness] = a.Harness
	labels[labelModel] = a.Model
	labels[labelTicket] = ""
	if a.OnTicket {
		labels[labelTicket] = onTicket
	}
	if a.TicketTitle != "" {
		labels[labelTitle] = a.TicketTitle
	}
	addresses := make([]string, 0, len(a.Repos))
	for _, repo := range a.Repos {
		addresses = append(addresses, repo.URL)
	}
	// No repo's address holds a space.
	labels[labelRepo] = strings.Join(addresses, " ")
	labels[labelMain] = ""
	if a.MainPicked && a.mainPickable() {
		labels[labelMain] = a.Repos[0].URL
	}
	if a.Hub != "" {
		labels[labelJoins] = a.Hub
	}
	if !a.HubToken.IsZero() {
		labels[labelHubTokenHash] = a.HubToken.String()
	}
	if a.StashKey != "" {
		labels[labelStashKey] = string(a.StashKey)
	}
	if a.Request != "" {
		labels[labelRequest] = a.Request
	}
	return labels
}

// AgentSelector is the labels that find the container of the agent named target, whatever its other labels say.
func AgentSelector(target string) map[string]string {
	return map[string]string{labelOwned: owned, labelAgent: target}
}

// ImageLabels are what an image ng builds carries, and every container ng makes: an agent's or a service's.
func ImageLabels() map[string]string {
	return map[string]string{labelOwned: owned}
}

// AgentFromLabels reads an agent back from its container's labels.
// It finds none on a container ng did not make, or whose labels do not have an agent's shape.
// A container with no ticket label was made before agents took tickets, so its agent was started on a name.
func AgentFromLabels(labels map[string]string) (Agent, bool) {
	agent := Agent{
		Target:  labels[labelAgent],
		Kind:    labels[labelKind],
		Harness: labels[labelHarness],
		Model:   labels[labelModel],
	}
	if labels[labelOwned] != owned || !IsAgentTarget(agent.Target) || !IsAgentKind(agent.Kind) || !IsHarnessID(agent.Harness) || !IsModel(agent.Model) {
		return Agent{}, false
	}
	switch labels[labelTicket] {
	case "":
	case onTicket:
		agent.OnTicket = true
		if _, ok := agent.Ticket(); !ok {
			return Agent{}, false
		}
		// Anyone with Docker can set a label, so the title is made safe again.
		agent.TicketTitle = safeTitle(labels[labelTitle])
	default:
		return Agent{}, false
	}
	// A container with no repo label clones nothing: it was started with no repo, or made before agents cloned.
	// An ng.branch label, which an older container carries, is ignored, since every agent starts on its default branch.
	if addresses := labels[labelRepo]; addresses != "" {
		for address := range strings.SplitSeq(addresses, " ") {
			repo, err := ParseRepo(address)
			if err != nil {
				return Agent{}, false
			}
			agent.Repos = append(agent.Repos, repo)
		}
	}
	// A container with no main label has no main repo the user picked: it was made before they could pick one.
	switch main := labels[labelMain]; {
	case main == "":
	case agent.mainPickable() && main == agent.Repos[0].URL:
		agent.MainPicked = true
	default:
		return Agent{}, false
	}
	// A container with no hub labels was made before ng had a hub.
	agent.Hub = labels[labelJoins]
	if text := labels[labelHubTokenHash]; text != "" {
		hash, ok := ParseTokenHash(text)
		if !ok {
			return Agent{}, false
		}
		agent.HubToken = hash
	}
	// Any other key is one this ng did not bind, so the agent is held and never typed a wrong key.
	if Key(labels[labelStashKey]) == KeyStash {
		agent.StashKey = KeyStash
	}
	if agent.Request = labels[labelRequest]; agent.Request != "" && !IsRequestKey(agent.Request) {
		return Agent{}, false
	}
	return agent, true
}

// AgentContainer is a container labelled as ng's, as Docker describes it.
type AgentContainer struct {
	Name   string
	Labels map[string]string
	State  ContainerState
	// ExitCode is what the container's last run ended with, and 0 for one that never ran.
	ExitCode int
	// Created is when Docker made the container, so an agent made again moves to the end of its kind.
	Created time.Time
	// Started is when its last run began, and zero for one that never ran.
	Started time.Time
	// Image is the image the container was made from, by the name it was given.
	Image string
	// Health is what the image's health check last said, which only the hub's has.
	Health ContainerHealth
}

// AgentState is how an agent is doing, as the user is shown it: what its harness signals while it runs, else a ContainerState, or failed.
// It is never planned on, so what is no container's state stays out of ContainerState.
type AgentState string

// The states an agent is shown in, beside a state Docker names otherwise.
const (
	AgentRunning = AgentState(ContainerRunning)
	AgentStopped = AgentState(ContainerStopped)
	// AgentFailed is a container that ended with an error: its boot refused, or Docker killed it. It is also a start that failed before Docker listed its agent.
	// A harness that quits or crashes ends its session cleanly, so its agent is stopped.
	AgentFailed AgentState = "failed"
	// AgentStarting is an agent this ng is starting, which Docker does not list yet.
	AgentStarting AgentState = "starting"
	// AgentGone is a worker the hub still knows whose container is gone.
	AgentGone AgentState = "gone"
)

// The states of an agent that runs and whose harness says what it is doing, in place of AgentRunning.
const (
	AgentWorking AgentState = "working"
	// AgentBlocked is an agent that cannot go on until someone answers its question or sees to its error.
	AgentBlocked AgentState = "blocked"
	// AgentWaiting is an agent that has not worked yet, or whose error someone cleared.
	AgentWaiting AgentState = "waiting"
	// AgentDone is an agent that finished its work, until it works again.
	AgentDone AgentState = "done"
)

// runs reports whether an agent in this state has a container that runs.
func (s AgentState) runs() bool {
	switch s {
	case AgentRunning, AgentWorking, AgentBlocked, AgentWaiting, AgentDone:
		return true
	}
	return false
}

// Down reports whether an agent in this state has a container that ended, by itself or not.
func (s AgentState) Down() bool { return s == AgentStopped || s == AgentFailed }

// BlockedOn is what a blocked agent needs someone for.
type BlockedOn string

// The reasons an agent is blocked.
const (
	BlockedOnQuestion BlockedOn = "question"
	BlockedOnError    BlockedOn = "error"
)

// mostMessage is the longest message shown, in bytes, and is as long as the signal lets one be.
const mostMessage = 2048

// Activity is what an agent is doing: what its harness signals while it runs, else only the state of its container.
type Activity struct {
	State AgentState `json:"state"`
	// BlockedOn is empty unless the agent is blocked.
	BlockedOn BlockedOn `json:"blocked_on"`
	// Message is the question or the error of a blocked agent, in its harness's words on one line, and is empty when the harness gave none.
	Message string `json:"message"`
}

// ParseActivity reads what ActivityFile holds, which is only ever what a harness signalled. The agent can write the file, so anything ng does not know is no activity.
func ParseActivity(data []byte) Activity {
	var read Activity
	if err := json.Unmarshal(data, &read); err != nil {
		return Activity{}
	}
	switch {
	case read.State == AgentWorking, read.State == AgentWaiting, read.State == AgentDone:
		return Activity{State: read.State}
	case read.State == AgentBlocked && (read.BlockedOn == BlockedOnQuestion || read.BlockedOn == BlockedOnError):
		read.Message = strings.Join(strings.Fields(Printable(read.Message)), " ")
		read.Message, _ = CutBytes(read.Message, mostMessage)
		return read
	}
	return Activity{}
}

// ListedAgent is one agent and how it is doing.
type ListedAgent struct {
	Agent
	Activity
	// Unread is why ng could not read what a running agent is doing, and is nil when it could.
	Unread *Diagnostic `json:"diagnostic,omitempty"`
	// Created orders the list and is not shown.
	Created time.Time `json:"-"`
	// Started is when its last run began: what ng typed before that is gone.
	Started time.Time `json:"-"`
}

// Listed reads the agent back from its container. It finds none in a container whose labels are not an agent's,
// or that is not named as its agent's, because every command reaches an agent by its container's name.
func (c AgentContainer) Listed() (ListedAgent, bool) {
	agent, found := AgentFromLabels(c.Labels)
	if !found || c.Name != agent.Container() {
		return ListedAgent{}, false
	}
	state := AgentState(c.State)
	if c.State == ContainerStopped && c.ExitCode != 0 {
		state = AgentFailed
	}
	return ListedAgent{Agent: agent, Activity: Activity{State: state}, Created: c.Created, Started: c.Started}, true
}

// Doing is a running agent once what it signalled was read. A harness that signalled nothing leaves it running, never a guess.
func (l ListedAgent) Doing(signalled Activity) ListedAgent {
	if signalled.State != "" {
		l.Activity = signalled
	}
	return l
}

// NotRead is the agent when reading its status failed with err.
func (l ListedAgent) NotRead(err error) ListedAgent {
	l.Unread = &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonCheckFailed,
		Summary:  "ng could not read what " + l.Named() + " is doing",
		Detail:   Printable(err.Error()),
		Fix:      "ng ls",
	}
	return l
}

// StartRequest is what a start was asked for, by the user or by an orchestrator's request.
type StartRequest struct {
	Target string
	Kind   string
	// Harness and Model are empty when the user named neither, and then the agent's own or the settings decide.
	Harness string
	Model   string
	Repos   RepoChoice
	// Main is what the user calls the repo an agent on a name starts in, and is empty when they named none.
	Main string
	// For is the orchestrator's request to start or restart its worker, and is nil for a start of the user's.
	For *HubRequest
	// Instruction is what the orchestrator first tells a worker to do.
	Instruction string
}

// HasWork reports whether agent, started afresh, is given its work by its ticket or by an orchestrator's instruction.
func (asked StartRequest) HasWork(agent Agent) bool {
	// A user's start does not hold what the orchestrator told its worker, such as how much of the ticket is its own.
	if asked.For == nil && agent.Request != "" {
		return false
	}
	return agent.OnTicket || strings.TrimSpace(asked.Instruction) != ""
}

// AgentSettings is what the settings file says about every agent.
type AgentSettings struct {
	File ConfigFile
	// Harness is each harness's settings, by harness ID.
	Harness map[string]HarnessSettings
	// Memory and PIDs limit each agent's container, as Docker's --memory and --pids-limit take them.
	Memory string
	PIDs   int
	// Ready is how long a start waits for the harness to say it is up.
	Ready time.Duration
	// ApproveRequests means each request of an orchestrator to start, stop, restart or remove a worker waits for the user's yes.
	ApproveRequests bool
	// Git is the name and email agents that clone a repo commit with, as far as the settings file gives them.
	Git GitIdentity
	// MaxWorkers is how many workers may run at once before an orchestrator's start of one is refused.
	MaxWorkers int
}

// StartSettings is what the settings file says about starting an agent.
type StartSettings struct {
	DefaultHarness string
	// Supported is each harness ng has, and Added is each of them that is added.
	Supported []string
	Added     []string
	// Harness is each harness's settings, by harness ID.
	Harness map[string]HarnessSettings
	// Secrets is the variables an agent of a harness gets a secret in, its logins and the git token, by harness ID.
	Secrets map[string][]string
	// Repos is every repo the settings file lists, the only ones an agent may clone.
	Repos []Repo
	// DefaultRepos is what default_repos picks of Repos, for a start that leaves it unsaid.
	DefaultRepos RepoChoice
	// Git is the name and email an agent that clones a repo commits with. What it leaves empty comes from this Mac's global git config.
	Git GitIdentity
	// MaxWorkers is how many workers may run at once before an orchestrator's start of one is refused.
	MaxWorkers int
}

// refusedEnv refuses the env of the harness an agent runs on when it sets a variable a login travels in, or the hub's address.
func (s StartSettings) refusedEnv(harness string) *Diagnostic {
	return s.Harness[harness].refusedEnv(harness, s.Secrets[harness])
}

// HarnessChoices is each harness a new agent may run on, the default first, then the others as added.
// usableDefault is the default when an agent may run on it, and is empty otherwise.
func (s StartSettings) HarnessChoices() (choices []string, usableDefault string) {
	choices = usableHarnesses(s)
	at := slices.Index(choices, s.DefaultHarness)
	if at < 0 {
		return choices, ""
	}
	return slices.Concat([]string{s.DefaultHarness}, choices[:at], choices[at+1:]), s.DefaultHarness
}

// ContainerState is whether an agent's container is there, and whether it runs. The zero value is ContainerMissing.
type ContainerState string

// The states a container can be in.
const (
	ContainerMissing ContainerState = ""
	ContainerRunning ContainerState = "running"
	// ContainerStopped is a container that is there and does not run, whether it ever ran or not.
	ContainerStopped ContainerState = "stopped"
	// ContainerRestarting is a container Docker is starting again after it stopped, by its restart policy.
	ContainerRestarting ContainerState = "restarting"
	// ContainerPaused is a container Docker froze when told to; it stays so until told to go on.
	ContainerPaused ContainerState = "paused"
	// ContainerDead is a container Docker could not remove or stop cleanly; it never runs again.
	ContainerDead ContainerState = "dead"
)

// Up reports whether the container runs, or Docker's restart policy is bringing it back.
func (s ContainerState) Up() bool {
	return s == ContainerRunning || s == ContainerRestarting
}

// HarnessState is how far the harness in an agent's container got, as the harness itself said.
// The zero value is HarnessNeverReady.
type HarnessState string

// The states a harness can be in.
const (
	// HarnessNeverReady is a harness that never came up, so it has no conversation to resume.
	HarnessNeverReady HarnessState = ""
	// HarnessReady is a harness that came up and still runs.
	HarnessReady HarnessState = "ready"
	// HarnessWasReady is a harness that came up once and does not run now.
	HarnessWasReady HarnessState = "was-ready"
	// HarnessResuming is a harness that came up before, and has not since a start last resumed it, whether or not it runs.
	HarnessResuming HarnessState = "resuming"
)

// BaseImageArch is the only architecture of Docker server ng-base is built for.
const BaseImageArch = "arm64"

// ContainerSpec is the container a new agent runs in.
type ContainerSpec struct {
	Agent Agent
	// Image is the tag of the image the container is made from: ng-base, or its kind's own.
	Image  string
	Memory string
	PIDs   int
	// Logins are the agent's credentials, each under the variable its provider's Env names.
	Logins map[string]Secret
	// Network is the hub's network the container is on, Hub where the hub listens on it, and HubToken the agent's own token there.
	Network  string
	Hub      netip.AddrPort
	HubToken Secret
	// MirrorsDir holds the mirror of each repo the agent clones, and GitToken is what it fetches and pushes them with.
	// Both are empty for an agent that clones nothing.
	MirrorsDir string
	GitToken   Secret
}

// GitTokenEnv is the variable that holds the user's gh token in an agent that clones a repo.
const GitTokenEnv = "GH_TOKEN"

// HarnessStateOf is how far a harness got, from its container's status, whether it runs now and when its container last started.
// Docker gives a file's time in whole seconds.
func HarnessStateOf(status AgentStatus, runs bool, lastRun time.Time) HarnessState {
	ready := status.Harness == string(HarnessReady)
	switch {
	case ready && runs:
		return HarnessReady
	case ready && !status.SaidAt.IsZero() && status.SaidAt.Before(lastRun.Truncate(time.Second)):
		// It was ready in a run before the last, which ended before it was ready again.
		return HarnessResuming
	case ready:
		return HarnessWasReady
	case status.CameUp:
		return HarnessResuming
	}
	return HarnessNeverReady
}

// StartSnapshot is what a start found in Docker, and in the kind's folder.
type StartSnapshot struct {
	// BaseImage means the image this ng builds its agents on is there.
	BaseImage bool
	// KindImage means a new agent's kind has its own Dockerfile, so the agent runs on the kind's own image.
	KindImage bool
	// KindImageBuilt means the kind's own image, as its Dockerfile stands now, is there.
	KindImageBuilt bool
	// Network means the hub's network is there.
	Network bool
	// HubDown means PlanHub has steps that bring this ng's hub up.
	HubDown bool
	// Hub is the container of this ng's hub, which a new agent is made to reach.
	Hub string
	// HubMembers is what the hub knows and the agents made to reach it, and is nil when the hub could not be read: down, or another ng's.
	HubMembers *HubMembers
	// HubRead means the start asked for HubMembers.
	HubRead bool
	// ServerArch is the architecture of Docker's server, as Docker names it.
	ServerArch string
	Container  ContainerState
	Harness    HarnessState
	// LastRun is when the container last started, and is zero for one that never did.
	LastRun time.Time
	// Standing is how the request the start is for stands, and is nil for a start of the user's.
	Standing *RequestStanding
	// Workers is counted only for an orchestrator's request.
	Workers RunningWorkers
	// UserStop is the record that the user stopped the agent of this name, and is nil when there is none.
	UserStop *UserStop
	// TicketStarted means an earlier start told the tracker work on the agent's ticket has begun.
	TicketStarted bool
	// Existing is the agent the container's labels record, and is empty when they record none.
	Existing Agent
	// Lookup is nil until a plan asks to read the ticket.
	Lookup *TicketLookup
	// GitIdentity is the name and email of this Mac's global git config, either empty when it has none, and is nil until a plan asks to read it.
	GitIdentity *GitIdentity
	// MirrorsRead means the mirrors a plan asked for with ReadMirrors are there and were fetched.
	MirrorsRead bool
	// Children is every ticket under the target, once ChildrenRead says a plan asked for them with ReadChildren.
	Children     []TicketChild
	ChildrenRead bool
}

// TicketLookup is which file defines each prefix, what the tracker said of the target when it is a ticket, and how the ticket's tracker stands on this Mac.
type TicketLookup struct {
	Prefixes TrackerIndex
	// Ticket is set exactly when the lookup ran the tracker's script to get the ticket, so a plan that runs the script again knows the lookup warned of it.
	// It is nil when the target is not a ticket, and when only its tracker was looked for.
	Ticket *TicketDetails
	// Unread is why the tracker files could not all be read, by a start that only tells the tracker, which then tells none.
	Unread []Diagnostic
	// Seed is how the ticket's tracker, as ng ships it, stands on this Mac, and is nil when ng ships no such tracker or could not look.
	Seed *TrackerSeed
}

// StartAction is one step of starting an agent.
type StartAction string

// The steps a start can take, in the order it takes them.
const (
	// ForgetStop forgets that the user stopped the agent, once its start is accepted.
	ForgetStop StartAction = "forget-user-stop"
	// StopFirst stops a running container, for a restart.
	StopFirst      StartAction = "stop-first"
	BuildBaseImage StartAction = "build-base-image"
	BuildKindImage StartAction = "build-kind-image"
	CreateNetwork  StartAction = "create-network"
	// EnsureHub brings up this ng's hub on the agents' network, before an agent that will reach it.
	EnsureHub       StartAction = "ensure-hub"
	CreateContainer StartAction = "create-container"
	// SyncHub makes the agent known to its hub, and has the hub forget any agent whose container is gone.
	SyncHub StartAction = "sync-hub"
	// LinkWorker makes the agent known to its hub as the worker of the orchestrator that asked for it, before it can run.
	LinkWorker     StartAction = "link-worker"
	StartContainer StartAction = "start-container"
	// SetGitIdentity sets the name and email the agent commits with in its global git config, on every start of an agent that clones a repo,
	// so an agent made before ng set them gets them too.
	SetGitIdentity StartAction = "set-git-identity"
	// CloneRepo clones each of the agent's repos, on its default branch, before its harness first starts, and does nothing to one already cloned.
	CloneRepo StartAction = "clone-repo"
	// StartHarness does nothing when the harness already runs, as one still coming up does.
	StartHarness StartAction = "start-harness"
	// ResumeHarness starts the harness on the conversation it had when it last ran, and does nothing when it already runs.
	ResumeHarness StartAction = "resume-harness"
	WaitForReady  StartAction = "wait-for-ready"
	// CheckLogin asks each provider the agent may use whether it accepts the agent's login.
	CheckLogin StartAction = "check-login"
	// StartTicket tells the tracker work on the ticket has begun, once the agent is ready and its login accepted.
	StartTicket StartAction = "start-ticket"
)

// NeedsYes reports whether the plan does more than look after a worker that runs already, which alone an orchestrator gets without the user's yes where requests wait for it.
// An action not named here needs the yes.
func (p StartPlan) NeedsYes() bool {
	return slices.ContainsFunc(p.Actions, func(a StartAction) bool {
		switch a {
		case ForgetStop, SyncHub, SetGitIdentity, WaitForReady, CheckLogin, StartTicket:
			return false
		}
		return true
	})
}

// Step is one step of a run as the user is shown it, and the actions it is made of.
type Step[A comparable] struct {
	Name    string
	Actions []A
}

// Steps is a run's steps, in order.
type Steps[A comparable] []Step[A]

// StartStep is one step of an agent's start.
type StartStep = Step[StartAction]

// StartSteps is an agent's start's steps, in order.
type StartSteps = Steps[StartAction]

// Steps is the plan's actions as the user is shown them. Creating the network is part of what needs it next, the hub or the container,
// so it takes that step's name and both are one step.
func (p StartPlan) Steps() StartSteps {
	return stepsOf(p.Actions, func(i int) string {
		if p.Actions[i] == CreateNetwork && i+1 < len(p.Actions) && (p.Actions[i+1] == CreateContainer || p.Actions[i+1] == EnsureHub) {
			return p.stepName(p.Actions[i+1])
		}
		return p.stepName(p.Actions[i])
	})
}

// stepsOf groups actions in order into steps by the name of each, so neighbours named alike are one step.
func stepsOf[A comparable](actions []A, name func(i int) string) Steps[A] {
	var steps Steps[A]
	for i, action := range actions {
		named := name(i)
		if last := len(steps) - 1; last >= 0 && steps[last].Name == named {
			steps[last].Actions = append(steps[last].Actions, action)
			continue
		}
		steps = append(steps, Step[A]{Name: named, Actions: []A{action}})
	}
	return steps
}

// Of is the step that holds action, and its number, counted from 1. found is false when no step holds it.
func (s Steps[A]) Of(action A) (number int, step Step[A], found bool) {
	for i, step := range s {
		if slices.Contains(step.Actions, action) {
			return i + 1, step, true
		}
	}
	return 0, Step[A]{}, false
}

// Ends reports whether action is the step's last, so the step is done once it is.
func (s Step[A]) Ends(action A) bool {
	return len(s.Actions) > 0 && s.Actions[len(s.Actions)-1] == action
}

func (p StartPlan) stepName(action StartAction) string {
	harness := p.Agent.Harness
	switch action {
	case ForgetStop:
		return "Forgetting that you stopped " + p.Agent.Named()
	case StopFirst:
		return "Stopping " + p.Agent.Container()
	case BuildBaseImage:
		return "Building ng-base"
	case BuildKindImage:
		return "Building the image of " + p.Agent.Kind
	case CreateNetwork, CreateContainer:
		return "Creating " + p.Agent.Container()
	case EnsureHub:
		return "Bringing up the hub"
	case SyncHub:
		return "Making " + p.Agent.Container() + " known to the hub"
	case LinkWorker:
		return "Giving " + p.Agent.Container() + " to its orchestrator"
	case StartContainer:
		return "Starting the sandbox"
	case SetGitIdentity:
		return "Setting git to commit as " + p.GitIdentity.String()
	case CloneRepo:
		branch := " on its default branch"
		if len(p.Agent.Repos) > 1 {
			branch = ", each on its default branch"
		}
		return "Cloning " + repoNames(p.Agent.Repos) + branch
	case StartHarness:
		return "Starting " + harness + withModel(p.Agent.Model)
	case ResumeHarness:
		return "Resuming " + harness + withModel(p.Agent.Model)
	case WaitForReady:
		return "Waiting for " + harness + " to be ready"
	case CheckLogin:
		return "Checking the login of " + harness
	case StartTicket:
		return "Telling " + p.Ticket.Tracker.Tracker + " work on " + p.Ticket.Ticket.String() + " has begun"
	}
	return string(action)
}

func withModel(model string) string {
	if model == "" {
		return " with its default model"
	}
	return ", model " + model
}

// TicketRead is how much of its ticket a start reads before it plans again.
type TicketRead string

const (
	// ReadNoTicket is a start that reads no ticket.
	ReadNoTicket TicketRead = ""
	// ReadTicketDetails reads what the tracker says of the ticket, for the agent's prompt, so a ticket that cannot be read refuses the start.
	ReadTicketDetails TicketRead = "details"
	// ReadTicketTracker reads only which tracker the ticket is on, to tell it work has begun, so a ticket that cannot be read only warns.
	ReadTicketTracker TicketRead = "tracker"
)

// StartPlan is the agent a start ends with, and what it does to get there.
// Refused is set when it may do nothing, and then Agent and Actions are empty.
type StartPlan struct {
	Agent   Agent
	Actions []StartAction
	// Abandoned is set beside Refused for a container the refused request had made, which never ran and is removed.
	Abandoned bool
	// ReadTicket is set when the plan stopped short, once it refused nothing else: the start looks the target's ticket up, then plans again.
	// A new agent whose target has a ticket's shape asks, and so does an agent on a ticket whose harness never came up or whose tracker was never told,
	// since an agent keeps what it was started on.
	ReadTicket TicketRead
	// ReadGitIdentity is set when the plan stopped short to ask for this Mac's git identity, which an agent that clones a repo commits with:
	// the start reads it, then plans again.
	ReadGitIdentity bool
	// ReadMirrors is set when the plan stopped short to have the mirrors of these repos looked at and fetched, for an agent on a name:
	// looking up a ticket already does it for every listed repo.
	ReadMirrors []Repo
	// ReadChildren is the ticket whose children the start reads when the plan stopped short to pick a new agent's kind, since none was named,
	// then plans again. It is nil when no children are read.
	ReadChildren *TicketOn
	// Picked is the kind ng picked from the ticket's children, and why, and is nil when the kind was named or the agent exists.
	Picked *KindPick
	// ReadHubMembers is set when the plan stopped short to ask the hub which agents it knows, for an agent already made to reach it:
	// the start asks inside the hub's container, then plans again.
	ReadHubMembers bool
	// Ticket is the ticket whose tracker is told work has begun once the agent's login is accepted, when no start told it before.
	// It is nil for an agent started on a name.
	Ticket *TicketOn
	// Details is what the tracker said of the ticket, for the prompt of an agent whose harness starts afresh.
	Details *TicketDetails
	// KindDirs is set for an agent with a main repo whose harness starts afresh.
	KindDirs []KindDir
	// Warnings is what the start will not do, and why, though it may do the rest.
	Warnings []Diagnostic
	Refused  *Diagnostic
	// Outdated is the warning StartTicket gives as it runs the tracker's script, when the script is outdated and no get of the ticket ran it, and warned, first.
	Outdated *Diagnostic
	// GitIdentity is what SetGitIdentity sets.
	GitIdentity GitIdentity
}

// PlanStart compares what was asked for to what a start found. An agent keeps its harness and model, as its container's labels hold them, so a start that names others is refused.
// A start for an orchestrator's request is held to that orchestrator's own worker, and never brings up the hub.
func PlanStart(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	var plan StartPlan
	if asked.For != nil {
		plan = planRequested(asked, settings, found)
	} else {
		plan = planWithHub(asked, settings, found).warnNoInstruction(asked, found.Container != ContainerMissing)
	}
	if found.UserStop != nil && plan.Refused == nil && !plan.Reads() {
		plan.Actions = slices.Insert(plan.Actions, 0, ForgetStop)
	}
	return plan
}

func planWithHub(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	plan := planStart(asked, settings, found)
	if plan.Refused != nil || plan.Reads() {
		return plan
	}
	if found.HubDown {
		plan.Actions = withHub(plan.Actions, found.Network)
	}
	return plan.joinHub(found)
}

// planRequested plans an orchestrator's start or restart of its own worker.
// One carried out again after ng run ended part way finishes what is left: what the container did since it was first begun says what was done.
func planRequested(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	exists := found.Container != ContainerMissing
	if refused := found.Standing.Refused(*asked.For, found.Existing, exists); refused != nil {
		return StartPlan{Agent: found.Existing, Refused: refused, Abandoned: exists && found.Standing.askerGone() && asked.For.leftUnrun(found.Existing, found.LastRun)}
	}
	ranSince := exists && found.Standing.ranSince(found.LastRun)
	if ranSince && found.Container == ContainerStopped && found.Harness == HarnessWasReady {
		// Starting it again would undo what whoever stopped it meant.
		return StartPlan{Refused: changedSince(found.Existing, "ran, and was stopped since you asked, so ng left it stopped")}
	}
	if refused := asked.refuseUserStopped(found, ranSince); refused != nil {
		return StartPlan{Refused: refused}
	}
	if refused := asked.refuseOverLimit(settings, found); refused != nil {
		return StartPlan{Agent: found.Existing, Refused: refused, Abandoned: exists && asked.For.leftUnrun(found.Existing, found.LastRun)}
	}
	stopsFirst := asked.For.Action == RequestRestart && found.Container == ContainerRunning && !ranSince
	if stopsFirst {
		found.Container = ContainerStopped
		if found.Harness == HarnessReady {
			found.Harness = HarnessWasReady
		}
	}
	// Only a start of the user's brings up the hub.
	found.HubDown = false
	plan := planWithHub(asked, settings, found)
	if plan.Refused != nil || plan.Reads() {
		return plan
	}
	if refused := asked.refuseInstruction(plan, ranSince); refused != nil {
		return StartPlan{Refused: refused}
	}
	plan = plan.warnNoInstruction(asked, exists)
	if ranSince && asked.Instruction != "" && !slices.Contains(plan.Actions, StartHarness) {
		// The user may have started it meanwhile, which hands it no instruction.
		plan.Warnings = append(plan.Warnings, MayLackInstruction(plan.Agent))
	}
	if !found.Standing.links(*asked.For, plan.Agent) {
		plan.Actions = insertAfterLast(plan.Actions, []StartAction{BuildBaseImage, BuildKindImage, CreateNetwork, CreateContainer, SyncHub}, LinkWorker)
	}
	if stopsFirst {
		plan.Actions = slices.Insert(plan.Actions, 0, StopFirst)
	}
	return plan
}

// refuseInstruction refuses a worker on a name that would start with nothing to do, and an instruction for a worker that already has its prompt.
func (asked StartRequest) refuseInstruction(plan StartPlan, ranSince bool) *Diagnostic {
	afresh := slices.Contains(plan.Actions, StartHarness)
	switch {
	case afresh && !asked.HasWork(plan.Agent):
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  plan.Agent.Named() + " would have nothing to do, since it is on a name and not on a ticket",
			Fix:      "call ng_request_start with its first instruction",
		}
	case !afresh && asked.Instruction != "" && !ranSince && plan.Agent.Request != asked.For.Key:
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonAlreadyExists,
			Summary:  plan.Agent.Named() + " was started before, so it takes no first instruction",
			Fix:      "start it with none, and send it the whole instruction with ng_message",
		}
	}
	return nil
}

// warnNoInstruction warns of a requested worker started afresh by a start that does not hold what its orchestrator told it, which only the request did.
func (p StartPlan) warnNoInstruction(asked StartRequest, exists bool) StartPlan {
	its := asked.For != nil && asked.For.Key == p.Agent.Request
	if !exists || !slices.Contains(p.Actions, StartHarness) || p.Agent.Request == "" || its || asked.Instruction != "" {
		return p
	}
	p.Warnings = append(p.Warnings, Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotFound,
		Summary:  p.Agent.Named() + " starts without any first instruction its orchestrator gave it",
		Detail:   "An orchestrator asked for it, and its harness never came up.",
		Fix:      "tell it what to do",
	})
	return p
}

// MayLackInstruction warns the orchestrator of a worker whose harness was already started, by this request or by someone who did not have its instruction.
func MayLackInstruction(worker Agent) Diagnostic {
	return Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotFound,
		Summary:  worker.Named() + " may not have your first instruction",
		Detail:   "Its harness was started before ng could hand it over.",
		Fix:      "ask it with ng_ask what it is working on, and send the instruction with ng_message if it is not yours",
	}
}

// Reads reports whether the plan asks for something to be read, and is planned again once it is.
func (p StartPlan) Reads() bool {
	return p.ReadTicket != ReadNoTicket || p.ReadGitIdentity || len(p.ReadMirrors) > 0 || p.ReadChildren != nil || p.ReadHubMembers
}

// withHub puts EnsureHub into actions once the images are built and the network is there, making the network first when it is missing.
func withHub(actions []StartAction, network bool) []StartAction {
	hub := []StartAction{EnsureHub}
	if !network && !slices.Contains(actions, CreateNetwork) {
		hub = []StartAction{CreateNetwork, EnsureHub}
	}
	return insertAfterLast(actions, []StartAction{BuildBaseImage, BuildKindImage, CreateNetwork}, hub...)
}

// insertAfterLast puts inserted after the last of actions that is one of after, or first when none is.
func insertAfterLast(actions, after []StartAction, inserted ...StartAction) []StartAction {
	at := 0
	for i, action := range actions {
		if slices.Contains(after, action) {
			at = i + 1
		}
	}
	return slices.Insert(slices.Clone(actions), at, inserted...)
}

func planStart(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	if refused := asked.Check(); refused != nil {
		return StartPlan{Refused: refused}
	}
	if found.Container == ContainerMissing {
		return planNewAgent(asked, settings, found)
	}
	if refused := differs(asked, found.Existing, settings); refused != nil {
		return StartPlan{Refused: refused}
	}
	plan := StartPlan{Agent: found.Existing}
	switch found.Container {
	case ContainerRunning:
		// A ready agent is given its name and email again, and its login may have been refused since, so it is checked again.
		if found.Harness == HarnessReady {
			if stopped := plan.commitAs(settings.Git, found.GitIdentity); stopped != nil {
				return *stopped
			}
			if slices.Contains(settings.Supported, found.Existing.Harness) {
				plan.Actions = append(plan.Actions, CheckLogin)
			}
			return tellTracker(plan, found)
		}
	case ContainerStopped:
		plan.Actions = []StartAction{StartContainer}
	default:
		return StartPlan{Refused: &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  found.Existing.Named() + " cannot be started from where its container stands",
			Detail:   "its container is " + string(found.Container),
		}}
	}
	if refused := refuseHarness(found.Existing.Harness, false, settings); refused != nil {
		if refused.Fix == "" {
			refused.Fix = Agent{Target: asked.Target}.RemoveCommand()
		}
		return StartPlan{Refused: refused}
	}
	if refused := settings.refusedEnv(found.Existing.Harness); refused != nil {
		return StartPlan{Refused: refused}
	}
	if stopped := plan.commitAs(settings.Git, found.GitIdentity); stopped != nil {
		return *stopped
	}
	// A harness that never came up is yet to be handed its prompt, which needs its ticket, and its kind's files from its main repo.
	if found.Harness == HarnessNeverReady {
		if found.Existing.OnTicket {
			if found.Lookup == nil {
				return StartPlan{Agent: found.Existing, ReadTicket: ReadTicketDetails}
			}
			ticket, refused := rereadTicket(found.Existing, *found.Lookup)
			if refused != nil {
				return StartPlan{Refused: refused}
			}
			plan.handTicket(ticket, found.Lookup.Ticket)
		} else if main, has := found.Existing.MainRepo(); has {
			if !found.MirrorsRead {
				return StartPlan{Agent: found.Existing, ReadMirrors: []Repo{main}}
			}
			plan.KindDirs = found.Existing.KindDirs(TrackerFile{})
		}
	}
	switch {
	case found.Harness != HarnessNeverReady:
		plan.Actions = append(plan.Actions, ResumeHarness)
	case found.Existing.HasRepo():
		// A harness that never came up may never have had its code: a clone an earlier start left undone is finished first.
		plan.Actions = append(plan.Actions, CloneRepo, StartHarness)
	default:
		plan.Actions = append(plan.Actions, StartHarness)
	}
	plan.Actions = append(plan.Actions, WaitForReady, CheckLogin)
	return tellTracker(plan, found)
}

func planNewAgent(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	harness, refused := pickHarness(asked.Harness, settings)
	if refused != nil {
		return StartPlan{Refused: refused}
	}
	model := asked.Model
	if model == "" {
		model = settings.Harness[harness].DefaultModel
		if !IsModel(model) {
			return StartPlan{Refused: badModel(harness)}
		}
	}
	if refused := settings.refusedEnv(harness); refused != nil {
		return StartPlan{Refused: refused}
	}
	picked, refused := settings.pickRepos(asked.Repos)
	if refused != nil {
		return StartPlan{Refused: refused}
	}
	plan := StartPlan{Agent: Agent{Target: asked.Target, Kind: asked.Kind, Harness: harness, Model: model, Hub: found.Hub}}
	if asked.For != nil {
		plan.Agent.Request = asked.For.Key
	}
	if _, shaped := ParseTicket(asked.Target); shaped && found.Lookup == nil {
		return StartPlan{Agent: plan.Agent, ReadTicket: ReadTicketDetails}
	}
	var lookup TicketLookup
	if found.Lookup != nil {
		lookup = *found.Lookup
	}
	ticket, refused := lookup.Prefixes.TicketOf(asked.Target)
	if asked.Kind == "" {
		ticket, refused = lookup.Prefixes.TicketToPick(asked.Target)
	}
	if refused != nil {
		return StartPlan{Refused: refused}
	}
	plan.Agent.OnTicket = ticket != nil
	var main *Repo
	if ticket != nil {
		details := lookup.Ticket
		repo, listed := FindRepo(settings.Repos, details.Repo)
		if !listed {
			return StartPlan{Refused: unlistedRepo(ticket.Ticket, details.Repo)}
		}
		if asked.Main != "" {
			return StartPlan{Refused: mainOnTicket(plan.Agent, &repo)}
		}
		main = &repo
		plan.Agent.TicketTitle = safeTitle(details.Title)
	} else if asked.Main != "" {
		repo, refused := mainOf(plan.Agent, asked.Main, picked, settings.Repos)
		if refused != nil {
			return StartPlan{Refused: refused}
		}
		main = &repo
	}
	if plan.Agent.Repos, refused = reposOf(main, picked); refused != nil {
		refused.Fix = plan.Agent.StartCommand() + " --repo " + plan.Agent.Repos[0].Name
		return StartPlan{Refused: refused}
	}
	plan.Agent.MainPicked = asked.Main != "" && plan.Agent.mainPickable()
	// The kind is picked before the ticket is handed over, since the kind's folders are named by it.
	if ticket != nil && asked.Kind == "" {
		if !found.ChildrenRead {
			return StartPlan{Agent: plan.Agent, ReadChildren: ticket}
		}
		pick := PickKind(ticket.Ticket, found.Children)
		plan.Agent.Kind, plan.Picked = pick.Kind, &pick
	}
	if ticket != nil {
		plan.handTicket(ticket, lookup.Ticket)
	} else {
		plan.KindDirs = plan.Agent.KindDirs(TrackerFile{})
	}
	if !found.BaseImage {
		if found.ServerArch != BaseImageArch {
			return StartPlan{Refused: &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "ng runs agents on Apple silicon only",
				Detail:   "Docker's server is " + found.ServerArch + ", and ng-base is built for " + BaseImageArch,
			}}
		}
		plan.Actions = append(plan.Actions, BuildBaseImage)
	}
	if found.KindImage && !found.KindImageBuilt {
		plan.Actions = append(plan.Actions, BuildKindImage)
	}
	if !found.Network {
		plan.Actions = append(plan.Actions, CreateNetwork)
	}
	plan.Actions = append(plan.Actions, CreateContainer, StartContainer)
	if stopped := plan.commitAs(settings.Git, found.GitIdentity); stopped != nil {
		return *stopped
	}
	if plan.Agent.HasRepo() {
		if found.Lookup == nil && !found.MirrorsRead {
			return StartPlan{Agent: plan.Agent, ReadMirrors: plan.Agent.Repos}
		}
		plan.Actions = append(plan.Actions, CloneRepo)
	}
	plan.Actions = append(plan.Actions, StartHarness, WaitForReady, CheckLogin)
	return tellTracker(plan, found)
}

// commitAs sets the name and email an agent that clones a repo commits with, on every start once its container runs.
// The settings file's name and email win, so this Mac's git config is read only for what they leave empty.
func (p *StartPlan) commitAs(configured GitIdentity, mac *GitIdentity) (stopped *StartPlan) {
	if !p.Agent.HasRepo() {
		return nil
	}
	identity := configured
	if identity.Name == "" || identity.Email == "" {
		if mac == nil {
			return &StartPlan{Agent: p.Agent, ReadGitIdentity: true}
		}
		identity = identity.or(*mac)
	}
	if refused := identity.refused(); refused != nil {
		return &StartPlan{Refused: refused}
	}
	p.Actions, p.GitIdentity = append(p.Actions, SetGitIdentity), identity
	return nil
}

// handTicket gives the plan what its agent's harness, started afresh, is handed of its ticket: the ticket's details, and where its kind's files are in the repo.
func (p *StartPlan) handTicket(ticket *TicketOn, details *TicketDetails) {
	p.Ticket, p.Details, p.KindDirs = ticket, details, p.Agent.KindDirs(ticket.Tracker)
}

// tellTracker ends the plan of an agent on a ticket by telling its tracker work has begun, once its login is accepted, when no start told it before.
func tellTracker(plan StartPlan, found StartSnapshot) StartPlan {
	if !plan.Agent.OnTicket || found.TicketStarted || !slices.Contains(plan.Actions, CheckLogin) {
		plan.Ticket = nil
		return plan
	}
	if plan.Ticket == nil {
		if found.Lookup == nil {
			return StartPlan{Agent: plan.Agent, ReadTicket: ReadTicketTracker}
		}
		on, unknown := trackerOf(plan.Agent, *found.Lookup)
		if on == nil {
			plan.Warnings = append(plan.Warnings, unknown)
			return plan
		}
		plan.Ticket = on
	}
	plan.Actions = append(plan.Actions, StartTicket)
	// A lookup that got the ticket ran the script already, and warned of an outdated one then.
	if found.Lookup != nil && found.Lookup.Ticket == nil {
		plan.Outdated = TrackerOutdated(found.Lookup.Seed)
	}
	return plan
}

// trackerOf is the tracker of the agent's ticket, or a warning that ng cannot tell which it is, so it tells none: the agent works whatever the tracker shows.
func trackerOf(agent Agent, found TicketLookup) (*TicketOn, Diagnostic) {
	ticket, _ := agent.Ticket()
	unknown := Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotFound,
		Summary:  "No tracker will be told work on " + ticket.String() + " has begun, since ng cannot tell which tracker it is on",
		Detail:   "no tracker file defines the prefix " + ticket.Prefix,
		Fix:      agent.TellAgain(),
	}
	why := found.Unread
	if len(why) == 0 {
		on, refused := found.Prefixes.TicketOf(agent.Target)
		if on != nil {
			return on, Diagnostic{}
		}
		if refused != nil {
			why = []Diagnostic{*refused}
		}
	}
	if len(why) == 0 {
		return nil, unknown
	}
	unknown.Reason = why[0].Reason
	details := make([]string, 0, len(why))
	for _, problem := range why {
		detail := problem.Summary
		if problem.Detail != "" {
			detail += ": " + problem.Detail
		}
		details = append(details, detail)
	}
	unknown.Detail = strings.Join(details, "; ")
	if why[0].Fix != "" {
		unknown.Fix = why[0].Fix + ", then " + agent.StartCommand()
	}
	return nil, unknown
}

// unlistedRepo refuses a ticket whose code is in a repo ng has no mirror of to clone it from.
func unlistedRepo(ticket Ticket, repo Repo) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  ticket.String() + " is in " + repo.Name + ", which is not one of the repos ng works on",
		Fix:      "ng repo add " + repo.URL,
	}
}

// rereadTicket is the ticket of an agent on one whose harness never came up, as found again.
// It is refused when no one tracker file defines the ticket's prefix any more, or when the ticket is now in another repo than the one the agent cloned,
// since the agent's prompt needs its own ticket.
func rereadTicket(agent Agent, found TicketLookup) (*TicketOn, *Diagnostic) {
	ticket, _ := agent.Ticket()
	main, cloned := agent.MainRepo()
	on, refused := found.Prefixes.TicketOf(agent.Target)
	switch {
	case refused != nil:
		return nil, refused
	case on == nil:
		return nil, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  agent.Named() + " cannot be handed its ticket, because no tracker file defines the prefix " + ticket.Prefix,
			Fix:      "define " + ticket.Prefix + " in a tracker file again, or " + agent.RemoveCommand(),
		}
	case cloned && !found.Ticket.Repo.Is(main):
		return nil, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  ticket.String() + " is now in " + found.Ticket.Repo.Name + ", but " + agent.Named() + " cloned " + main.Name,
			Detail:   on.Tracker.Where() + " defines the prefix " + ticket.Prefix,
			Fix:      agent.RemoveCommand() + ", then start it again",
		}
	}
	return on, nil
}

func pickHarness(asked string, settings StartSettings) (string, *Diagnostic) {
	if asked != "" {
		return asked, refuseHarness(asked, false, settings)
	}
	if settings.DefaultHarness != "" {
		return settings.DefaultHarness, refuseHarness(settings.DefaultHarness, true, settings)
	}
	usable := usableHarnesses(settings)
	switch len(usable) {
	case 1:
		return usable[0], nil
	case 0:
		return "", &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "No harness ng has is added",
			Detail:   listed("added", settings.Added),
			Fix:      addHarness + "<harness>",
		}
	}
	return "", &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "Several harnesses are added and none is the default",
		Detail:   listed("added", usable),
		Fix:      "pass --harness <harness>, or set default_harness in config.toml",
	}
}

// usableHarnesses is each added harness that ng has, once. The settings file may add one twice, or one ng does not have.
func usableHarnesses(settings StartSettings) []string {
	var usable []string
	for _, id := range settings.Added {
		if slices.Contains(settings.Supported, id) && !slices.Contains(usable, id) {
			usable = append(usable, id)
		}
	}
	return usable
}

// refuseHarness says why no agent can run on the harness id, and is nil when one can.
// isDefault means id is the settings file's default_harness, which the user did not type.
func refuseHarness(id string, isDefault bool, settings StartSettings) *Diagnostic {
	refused := Diagnostic{Severity: SeverityError, Reason: ReasonNotFound}
	switch {
	case !slices.Contains(settings.Supported, id):
		refused.Summary = noSuchHarness(id)
		refused.Detail = listed("ng has", settings.Supported)
		if isDefault {
			refused.Summary = "default_harness is " + shown(id) + ", and " + refused.Summary
			refused.Fix = "set default_harness in config.toml to a harness ng has"
		}
	case !slices.Contains(settings.Added, id):
		refused.Summary = id + " is not an added harness"
		if isDefault {
			refused.Summary = "default_harness is " + id + ", which is not an added harness"
		}
		refused.Detail = listed("added", settings.Added)
		refused.Fix = addHarness + id
	default:
		return nil
	}
	return &refused
}

// badModel refuses a model's name. defaultOf is the harness whose default model it is, and is empty for one the user asked for.
func badModel(defaultOf string) *Diagnostic {
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "The model's name cannot be used",
		Detail:   "a model starts with a letter or a digit, and holds only letters, digits and . _ : / @ [ ] -",
	}
	if defaultOf != "" {
		refused.Summary = "The default model of " + defaultOf + " cannot be used"
		refused.Fix = "set default_model under [harness." + defaultOf + "] in config.toml"
	}
	return &refused
}

func listed(what string, ids []string) string {
	if len(ids) == 0 {
		return what + ": none"
	}
	each := make([]string, 0, len(ids))
	for _, id := range ids {
		each = append(each, shown(id))
	}
	return what + ": " + strings.Join(each, ", ")
}

// shown quotes an ID from the settings file that is no harness ID, so nothing in it is printed as written.
func shown(id string) string {
	if IsHarnessID(id) {
		return id
	}
	return strconv.Quote(id)
}

// Check refuses a target, a kind or a model that may not become a name, a label or an argument.
func (asked StartRequest) Check() *Diagnostic {
	if !IsModel(asked.Model) {
		return badModel("")
	}
	if refused := CheckTarget(asked.Target); refused != nil {
		return refused
	}
	if asked.Kind == "" {
		if _, shaped := ParseTicket(asked.Target); !shaped {
			refused := NeedsKind(asked.Target)
			return &refused
		}
		return nil
	}
	if IsAgentKind(asked.Kind) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "The kind's name cannot be used",
		Detail:   "a kind is up to 31 lowercase letters, digits and dashes, and starts with a letter",
	}
}

// CheckTarget refuses a target that may not become an agent's name, and is nil for one that may.
func CheckTarget(target string) *Diagnostic {
	if IsAgentTarget(target) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "The agent's name cannot be used",
		Detail:   "an agent is named by an issue number, or by up to 31 lowercase letters, digits and dashes that start with a letter and are not a name ng keeps for itself",
	}
}

func differs(asked StartRequest, existing Agent, settings StartSettings) *Diagnostic {
	if existing.Target != asked.Target {
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonAlreadyExists,
			Summary:  "A container named " + Agent{Target: asked.Target}.Container() + " exists, and it is not agent " + asked.Target,
			Detail:   "its labels do not record this agent, so ng leaves it alone; remove or rename it to use this name",
		}
	}
	var unusable *Diagnostic
	if asked.Harness != "" && asked.Harness != existing.Harness {
		unusable = refuseHarness(asked.Harness, false, settings)
	}
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Fix:      Agent{Target: asked.Target}.RemoveCommand(),
	}
	named := existing.Named()
	switch {
	case unusable != nil && !slices.Contains(settings.Supported, asked.Harness):
		return unusable
	case asked.Kind != "" && existing.Kind != asked.Kind:
		refused.Summary = named + " already exists"
		refused.Detail = "one agent per issue or name, whatever its kind"
	case asked.Harness != "" && asked.Harness != existing.Harness, asked.Model != "" && asked.Model != existing.Model:
		refused.Summary = named + " already exists with another harness or model"
		refused.Detail = "it has " + runsOn(existing) + ", and an agent keeps the harness and model it started with"
		if unusable != nil {
			// Removing the agent would not help: the harness asked for is not added.
			refused.Fix = ""
		}
	default:
		if refused := asked.Repos.refuseOthers(existing, settings.Repos); refused != nil {
			return refused
		}
		return refuseOtherMain(asked.Main, existing, settings.Repos)
	}
	return &refused
}

func runsOn(a Agent) string {
	if a.Model == "" {
		return a.Harness + " with its default model"
	}
	return a.Harness + " with model " + a.Model
}

// EndAction is one step of stopping or removing an agent.
type EndAction string

// The steps a stop or a removal can take.
const (
	StopContainer   EndAction = "stop-container"
	RemoveContainer EndAction = "remove-container"
	// RevokeHubToken has this ng's hub forget the removed agent's token.
	RevokeHubToken EndAction = "revoke-hub-token"
	// RecordUserStop records that the user stopped the agent, and ForgetUserStop forgets it with the agent.
	RecordUserStop EndAction = "record-user-stop"
	ForgetUserStop EndAction = "forget-user-stop"
)

// PlanStop stops a running container. A stopped or missing agent plans nothing, and a container in any other state is refused.
func PlanStop(found Agent, state ContainerState) ([]EndAction, *Diagnostic) {
	switch state {
	case ContainerMissing, ContainerStopped:
		return nil, nil
	case ContainerRunning:
		return []EndAction{StopContainer}, nil
	}
	return nil, &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  found.Named() + " cannot be stopped from where its container stands",
		Detail:   "its container is " + string(state),
		Fix:      found.RemoveCommand(),
	}
}

// PlanRequestedStop is PlanStop for an orchestrator's request: only of its own worker, and never of one started again since the request was first begun.
func PlanRequestedStop(request HubRequest, standing RequestStanding, found Agent, container AgentContainer) ([]EndAction, *Diagnostic) {
	if refused := standing.refusedEnd(request, found, container); refused != nil {
		return nil, refused
	}
	return PlanStop(found, container.State)
}

// changedSince is the answer to a request carried out again, on a worker someone has changed in between.
func changedSince(worker Agent, how string) *Diagnostic {
	return &Diagnostic{Severity: SeverityError, Reason: ReasonUnusable, Summary: worker.Named() + " " + how, Fix: "ask again if that is not what you want"}
}

// PlanRemove removes a container that is there, whatever its state, then revokes its token when it was made to reach hub, this ng's, and forgets that the user stopped it.
// Of a missing agent it only forgets that stop, which outlives a removal by its orchestrator: the next start has the hub forget a token whose container is gone.
func PlanRemove(found Agent, state ContainerState, hub string, stopped *UserStop) ([]EndAction, *Diagnostic) {
	var actions []EndAction
	if state != ContainerMissing {
		actions = append(actions, RemoveContainer)
		if found.Reaches(hub) {
			actions = append(actions, RevokeHubToken)
		}
	}
	if stopped != nil {
		actions = append(actions, ForgetUserStop)
	}
	return actions, nil
}

// RemoveAsked is an orchestrator's request to remove its worker, and what ng found for it.
type RemoveAsked struct {
	Request  HubRequest
	Standing RequestStanding
	// Hub is the container of this ng's hub.
	Hub string
	// Lost is nil until it was read, which a plan asks for.
	Lost *Lost
}

// RemovePlan is what an orchestrator's removal does.
type RemovePlan struct {
	Actions []EndAction
	// ReadLost means nothing else refuses the removal, so what would be lost is to be read and the run planned again.
	ReadLost bool
	Refused  *Diagnostic
}

// PlanRequestedRemove removes only the orchestrator's own worker, and only when nothing is lost by it, or exactly what the request says to discard.
// It keeps the record that the user stopped the worker, so a start under its name still waits for them to agree.
func PlanRequestedRemove(asked RemoveAsked, found Agent, container AgentContainer) RemovePlan {
	if refused := asked.Standing.refusedEnd(asked.Request, found, container); refused != nil {
		return RemovePlan{Refused: refused}
	}
	var details RemoveDetails
	if err := decodeReply([]byte(asked.Request.Details), &details); err != nil {
		return RemovePlan{Refused: unreadableChoices()}
	}
	switch {
	case container.State == ContainerMissing:
		return RemovePlan{}
	case asked.Lost == nil:
		return RemovePlan{ReadLost: true}
	case len(asked.Lost.Repos) > 0 && details.Discard != asked.Lost.ID:
		return RemovePlan{Refused: asked.Lost.refused(found, details.Discard != "")}
	}
	actions, refused := PlanRemove(found, container.State, asked.Hub, nil)
	return RemovePlan{Actions: actions, Refused: refused}
}
