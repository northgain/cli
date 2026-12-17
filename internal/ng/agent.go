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

// IsAgentTarget reports whether target can name an agent: an issue number, or a name.
func IsAgentTarget(target string) bool {
	return issueNumber.MatchString(target) || agentName.MatchString(target)
}

// IsAgentKind reports whether kind has the shape of a kind, which names a folder of the user's config.
func IsAgentKind(kind string) bool {
	return agentName.MatchString(kind)
}

// Agent is one harness in its own container. Target alone tells agents apart, whatever their kind.
type Agent struct {
	// Target is the issue number or the name the agent was started for.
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

// PickHarness is the harness an agent starts with: the one asked for, else the preferred one, else the only one added.
// It refuses one that is not in added, and refuses to guess among several.
func PickHarness(asked, preferred string, added []string) (string, *Diagnostic) {
	seen := "added: none"
	if len(added) > 0 {
		seen = "added: " + strings.Join(added, ", ")
	}
	pick, summary := asked, asked+" is not an added harness"
	if pick == "" {
		pick, summary = preferred, "default_harness is "+preferred+", which is not an added harness"
	}
	switch {
	case pick != "" && !slices.Contains(added, pick):
		return "", &Diagnostic{Severity: SeverityError, Reason: ReasonNotFound, Summary: summary, Detail: seen, Fix: "ng harness add " + pick}
	case pick != "":
		return pick, nil
	case len(added) == 1:
		return added[0], nil
	case len(added) == 0:
		return "", &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "No harness is added",
			Detail:   seen,
			Fix:      "ng harness add <harness>",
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

// ContainerState is whether an agent's container is there, and whether it runs. The zero value is ContainerMissing.
type ContainerState string

// The states a container can be in.
const (
	ContainerMissing ContainerState = ""
	ContainerRunning ContainerState = "running"
	// ContainerStopped is a container that is there and does not run, whether it ever ran or not.
	ContainerStopped ContainerState = "stopped"
)

// StartSnapshot is what a start found in Docker.
type StartSnapshot struct {
	// BaseImage means the image this ng builds its agents on is there.
	BaseImage bool
	Container ContainerState
	// Existing is the agent the container's labels record. It is set when Container is not ContainerMissing.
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
	WaitForReady    StartAction = "wait-for-ready"
)

// StartPlan is what a start does. Refused is set when it may do nothing, and then Actions is empty.
type StartPlan struct {
	Actions []StartAction
	Refused *Diagnostic
}

// PlanStart compares the agent that is wanted to what a start found.
// A container's labels never change, so one that records another agent is refused and never replaced.
func PlanStart(wanted Agent, found StartSnapshot) StartPlan {
	if found.Container == ContainerMissing {
		actions := []StartAction{CreateContainer, StartContainer, StartHarness, WaitForReady}
		if !found.BaseImage {
			actions = append([]StartAction{BuildBaseImage}, actions...)
		}
		return StartPlan{Actions: actions}
	}
	if refused := differs(wanted, found.Existing); refused != nil {
		return StartPlan{Refused: refused}
	}
	if found.Container == ContainerRunning {
		return StartPlan{}
	}
	return StartPlan{Actions: []StartAction{StartContainer, StartHarness, WaitForReady}}
}

func differs(wanted, existing Agent) *Diagnostic {
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Fix:      "ng rm " + existing.Target,
	}
	switch {
	case existing.Kind != wanted.Kind:
		refused.Summary = existing.Kind + " " + existing.Target + " already exists"
		refused.Detail = "one agent per issue or name, whatever its kind"
	case existing.Harness != wanted.Harness || existing.Model != wanted.Model:
		refused.Summary = existing.Kind + " " + existing.Target + " already exists with another harness or model"
		refused.Detail = "it has " + runsOn(existing) + ", not " + runsOn(wanted)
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
