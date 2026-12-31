package ng

import (
	"errors"
	"time"
)

// ReadRoute is how ng reads an agent's conversation or its repos without changing it.
type ReadRoute int

const (
	// ReadInAgent runs the read in the agent's own container, which runs.
	ReadInAgent ReadRoute = iota
	// ReadInReader copies what the read needs into a container made only to read, so a stopped agent is never started.
	ReadInReader
)

// labelReaderOf is the label on a reader, naming the agent it reads. A reader carries none of an agent's labels, so ng ls never lists it.
const labelReaderOf = "ng.reader-of"

// mostReaderAge is longer than any read takes, its cleanup included: a reader older than it is one an ng that ended left behind.
const mostReaderAge = 5 * time.Minute

// ReadRouteOf says how to read an agent whose container is in state, or why it cannot be read now.
// A missing container is refused before, by whoever found the agent.
func ReadRouteOf(agent Agent, state ContainerState) (ReadRoute, *Diagnostic) {
	switch state {
	case ContainerRunning:
		return ReadInAgent, nil
	case ContainerStopped:
		return ReadInReader, nil
	}
	refused := &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  agent.Named() + " cannot be read while its container is " + string(state),
		Detail:   "only a container that runs or is stopped can be read",
	}
	switch state {
	case ContainerPaused:
		refused.Fix = "docker container unpause " + agent.Container()
	case ContainerRestarting:
		refused.Fix = "wait for Docker to finish starting it, then run this again"
	case ContainerDead:
		refused.Fix = agent.RemoveCommand()
	default:
		refused.Fix = "wait for Docker to finish with it, then run this again"
	}
	return 0, refused
}

// ReaderContainer names a reader of the agent. suffix tells apart readers made at once.
// No agent's target holds an underscore, so a reader's name is never an agent's container's.
func (a Agent) ReaderContainer(suffix string) string {
	return a.Container() + "_read-" + suffix
}

// ReaderLabels are what a reader of the agent carries.
func (a Agent) ReaderLabels() map[string]string {
	return map[string]string{labelReaderOf: a.Target}
}

// ReaderStale reports whether a reader created then is one no read can still be using at now.
func ReaderStale(created, now time.Time) bool {
	return now.Sub(created) > mostReaderAge
}

// CannotRead says the agent's image lacks a program reading it needs, because the agent was made before ng read it so.
func (a Agent) CannotRead(what string) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonOutdated,
		Summary:  "ng cannot read the " + what + " of " + a.Named(),
		Detail:   "it was made before ng could read it: its image lacks a program the read needs",
		Fix:      a.RemoveCommand() + ", then " + a.StartCommand(),
	}
}

// ErrLacksProgram says a container has no program a read needs.
var ErrLacksProgram = errors.New("the container lacks a program the read needs")

// Reader is a container made only to read an agent, and when it was made.
type Reader struct {
	Name    string
	Created time.Time
}

// Copied is what a copy into a reader left out.
type Copied struct {
	// CutAt is the path, in the folder copied, of the first entry past the most bytes: it and every later entry were left out.
	// It is empty when everything fit.
	CutAt string
}

// ReadSpec is one read, run as the agent from Dir.
type ReadSpec struct {
	Container string
	Dir       string
	Command   []string
}

// ReaderSpec is a container made from an agent's image only to run one read, as the agent from Dir, sealed from every network.
type ReaderSpec struct {
	Name string
	// Image is the ID of the agent's image, which stays while its container does.
	Image   string
	Labels  map[string]string
	Dir     string
	Command []string
}

// CopySpec is a folder copied from one container into the same place in another, kept to what it says.
type CopySpec struct {
	From, To string
	// Folder is under AgentHome, and Keep is what of it to copy, as Conversation.Keep says.
	Folder string
	Keep   []string
	// Most is the most bytes of files copied. Entries past it are left out, the first named in the copy's result.
	Most int64
}
