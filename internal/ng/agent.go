package ng

import (
	"regexp"
	"slices"
	"strings"
)

var (
	agentName   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	issueNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
)

// The labels on an agent's container. They are the only record of the agent.
const (
	labelOwned   = "ng"
	labelAgent   = "ng.agent"
	labelKind    = "ng.kind"
	labelHarness = "ng.harness"
	labelModel   = "ng.model"

	owned = "1"
)

// IsAgentTarget reports whether target can name an agent: an issue number, or a name ng does not keep for itself.
func IsAgentTarget(target string) bool {
	return issueNumber.MatchString(target) || agentName.MatchString(target) && !reserved(target)
}

// reserved reports whether name would give an agent's container the name of one ng runs for itself.
func reserved(name string) bool {
	switch name {
	case "base", "hub", "postgres", "proxy", "redis":
		return true
	}
	return false
}

// IsAgentKind reports whether kind has the shape of a kind, which names a folder of the user's config.
func IsAgentKind(kind string) bool {
	return agentName.MatchString(kind)
}

// Agent is one harness in its own container. Target alone tells agents apart, whatever their kind.
type Agent struct {
	Target  string `json:"agent"`
	Kind    string `json:"kind"`
	Harness string `json:"harness"`
	// Model is passed to the harness as it is. Empty means the harness's own default.
	Model string `json:"model"`
}

// Container names the agent's container.
func (a Agent) Container() string {
	return "ng-" + a.Target
}

// Labels are what the agent's container carries.
func (a Agent) Labels() map[string]string {
	return map[string]string{
		labelOwned:   owned,
		labelAgent:   a.Target,
		labelKind:    a.Kind,
		labelHarness: a.Harness,
		labelModel:   a.Model,
	}
}

// AgentFromLabels reads an agent back from its container's labels.
// It finds none on a container ng did not make, or whose labels do not have an agent's shape.
func AgentFromLabels(labels map[string]string) (Agent, bool) {
	agent := Agent{
		Target:  labels[labelAgent],
		Kind:    labels[labelKind],
		Harness: labels[labelHarness],
		Model:   labels[labelModel],
	}
	if labels[labelOwned] != owned || !IsAgentTarget(agent.Target) || !IsAgentKind(agent.Kind) || !IsHarnessID(agent.Harness) {
		return Agent{}, false
	}
	return agent, true
}

// StartRequest is what the user asked a start for.
type StartRequest struct {
	Target string
	Kind   string
	// Harness and Model are empty when the user named neither, and then the agent's own or the settings decide.
	Harness string
	Model   string
}

// StartSettings is what the settings file says about starting an agent.
type StartSettings struct {
	DefaultHarness string
	// Added is each added harness that ng supports.
	Added []string
	// DefaultModels is each harness's default model, by harness ID.
	DefaultModels map[string]string
}

// ContainerState is whether an agent's container is there, and whether it runs. The zero value is ContainerMissing.
type ContainerState string

// The states a container can be in.
const (
	ContainerMissing ContainerState = ""
	// ContainerCreated is a container that never ran, so its harness has no conversation to resume.
	ContainerCreated ContainerState = "created"
	ContainerRunning ContainerState = "running"
	ContainerStopped ContainerState = "stopped"
	// ContainerUnknown is a container with the agent's name whose labels record no agent.
	ContainerUnknown ContainerState = "unknown"
)

// StartSnapshot is what a start found in Docker.
type StartSnapshot struct {
	// BaseImage means the image this ng builds its agents on is there.
	BaseImage bool
	Container ContainerState
	// Existing is the agent the container's labels record, when they record one.
	Existing Agent
}

// StartAction is one step of starting an agent.
type StartAction string

// The steps a start can take, in the order it takes them.
const (
	BuildBaseImage  StartAction = "build-base-image"
	CreateContainer StartAction = "create-container"
	StartContainer  StartAction = "start-container"
	StartHarness    StartAction = "start-harness"
	// ResumeHarness starts the harness on the conversation it had when the container stopped.
	ResumeHarness StartAction = "resume-harness"
	WaitForReady  StartAction = "wait-for-ready"
)

// StartPlan is the agent a start ends with, and what it does to get there.
// Refused is set when it may do nothing, and then Agent and Actions are empty.
type StartPlan struct {
	Agent   Agent
	Actions []StartAction
	Refused *Diagnostic
}

// PlanStart compares what was asked for to what a start found.
// A container's labels never change, so an agent keeps its harness and model, and a start that names others is refused.
func PlanStart(asked StartRequest, settings StartSettings, found StartSnapshot) StartPlan {
	switch found.Container {
	case ContainerMissing:
		return planNewAgent(asked, settings, found.BaseImage)
	case ContainerUnknown:
		container := Agent{Target: asked.Target}.Container()
		return StartPlan{Refused: &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonAlreadyExists,
			Summary:  "A container named " + container + " exists, and it is not an agent",
			Detail:   "its labels do not record an agent, so ng leaves it alone; remove or rename it to use this name",
		}}
	}
	if refused := differs(asked, found.Existing); refused != nil {
		return StartPlan{Refused: refused}
	}
	plan := StartPlan{Agent: found.Existing}
	switch found.Container {
	case ContainerCreated:
		plan.Actions = []StartAction{StartContainer, StartHarness, WaitForReady}
	case ContainerStopped:
		plan.Actions = []StartAction{StartContainer, ResumeHarness, WaitForReady}
	}
	return plan
}

func planNewAgent(asked StartRequest, settings StartSettings, baseImage bool) StartPlan {
	harness, refused := pickHarness(asked.Harness, settings.DefaultHarness, settings.Added)
	if refused != nil {
		return StartPlan{Refused: refused}
	}
	model := asked.Model
	if model == "" {
		model = settings.DefaultModels[harness]
	}
	plan := StartPlan{Agent: Agent{Target: asked.Target, Kind: asked.Kind, Harness: harness, Model: model}}
	if !baseImage {
		plan.Actions = append(plan.Actions, BuildBaseImage)
	}
	plan.Actions = append(plan.Actions, CreateContainer, StartContainer, StartHarness, WaitForReady)
	return plan
}

// pickHarness is the harness a new agent starts with: the one asked for, else the default, else the only one added.
func pickHarness(asked, preferred string, added []string) (string, *Diagnostic) {
	seen := "added: none"
	if len(added) > 0 {
		seen = "added: " + strings.Join(added, ", ")
	}
	notAdded := func(id, summary string) (string, *Diagnostic) {
		if slices.Contains(added, id) {
			return id, nil
		}
		return "", &Diagnostic{Severity: SeverityError, Reason: ReasonNotFound, Summary: summary, Detail: seen, Fix: addHarness + id}
	}
	switch {
	case asked != "":
		return notAdded(asked, asked+" is not an added harness")
	case preferred != "":
		return notAdded(preferred, "default_harness is "+preferred+", which is not an added harness")
	case len(added) == 1:
		return added[0], nil
	case len(added) == 0:
		return "", &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "No harness is added",
			Detail:   seen,
			Fix:      addHarness + "<harness>",
		}
	}
	return "", &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "Several harnesses are added and none is the default",
		Detail:   seen,
		Fix:      "pass --harness <harness>, or set default_harness in config.toml",
	}
}

func differs(asked StartRequest, existing Agent) *Diagnostic {
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Fix:      "ng rm " + asked.Target,
	}
	named := existing.Kind + " " + asked.Target
	switch {
	case existing.Kind != asked.Kind:
		refused.Summary = named + " already exists"
		refused.Detail = "one agent per issue or name, whatever its kind"
	case asked.Harness != "" && asked.Harness != existing.Harness, asked.Model != "" && asked.Model != existing.Model:
		refused.Summary = named + " already exists with another harness or model"
		refused.Detail = "it has " + runsOn(existing) + ", and an agent keeps the harness and model it started with"
	default:
		return nil
	}
	return &refused
}

func runsOn(a Agent) string {
	if a.Model == "" {
		return a.Harness + " with its default model"
	}
	return a.Harness + " with model " + a.Model
}
