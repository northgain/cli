package ng

import "time"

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

// MostReaderAge is longer than any read takes, its cleanup included: a reader older than it is one an ng that ended left behind.
const MostReaderAge = 5 * time.Minute

// ReadRouteOf says how to read an agent whose container is in state, or why it cannot be read now.
// A missing container is refused before, by whoever found the agent.
func ReadRouteOf(agent Agent, state ContainerState) (ReadRoute, *Diagnostic) {
	switch state {
	case ContainerRunning:
		return ReadInAgent, nil
	case ContainerStopped:
		return ReadInReader, nil
	}
	return 0, &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  agent.Named() + " cannot be read while its container is " + string(state),
		Detail:   "only a container that runs or is stopped can be read",
		Fix:      "wait for Docker to finish with it, then run this again",
	}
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
	return now.Sub(created) > MostReaderAge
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
