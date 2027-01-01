package ngtest

import (
	"context"
	"errors"
	"io"

	"github.com/northgain/cli/internal/ng"
)

// LaunchAgentPlace is where a Mac whose user is dev keeps LaunchAgents.
func LaunchAgentPlace() ng.LaunchAgentPlace {
	return ng.LaunchAgentPlace{Dir: "/home/dev/Library/LaunchAgents", Logs: "/home/dev/.local/state/ng/logs", UID: 501}
}

// Launchd is this Mac's LaunchAgents, and the lock of the ng run that one of them keeps going.
type Launchd struct {
	Found ng.LaunchAgentFound
	// Others is the LaunchAgents on this Mac beside this ng's.
	Others []ng.InstalledLaunchAgent
	// Fails is why launchd does nothing it is asked to, and Ends means each ng run it starts ends at once.
	Fails error
	Ends  bool
	// FindErr fails every look.
	FindErr error
	Calls   []string
	// WhileWaiting, when set, is what another ng does before it lets go of the agent's lock.
	WhileWaiting func()
	// Held means the agent's lock is taken.
	Held bool
}

// TakeLaunchAgent takes the agent's lock.
func (l *Launchd) TakeLaunchAgent(context.Context, string) (io.Closer, error) {
	if l.WhileWaiting != nil {
		l.WhileWaiting()
	}
	l.Held = true
	return Closer(func() { l.Held = false }), nil
}

// KeptGoing is a Mac whose launchd keeps ng run going.
func KeptGoing() *Launchd {
	return &Launchd{Found: ng.LaunchAgentFound{State: ng.LaunchAgentState{File: ng.LaunchAgentCurrent, Loaded: true}, Runs: true}}
}

// Find reports how the agent stands.
func (l *Launchd) Find(context.Context, ng.LaunchAgent) (ng.LaunchAgentState, error) {
	return l.Found.State, l.FindErr
}

// RunnerRuns reports whether ng run runs.
func (l *Launchd) RunnerRuns(context.Context, string) (bool, error) { return l.Found.Runs, nil }

// Install writes and loads the agent, whose ng run then runs, unless Fails or Ends says it does not.
func (l *Launchd) Install(_ context.Context, agent ng.LaunchAgent) (wrote bool, err error) {
	l.Calls = append(l.Calls, "install "+agent.Label)
	if !l.Held {
		return false, errors.New("install with no lock")
	}
	if l.Fails != nil {
		l.Found = ng.LaunchAgentFound{State: ng.LaunchAgentState{File: ng.LaunchAgentCurrent}}
		return true, l.Fails
	}
	l.Found = ng.LaunchAgentFound{State: ng.LaunchAgentState{File: ng.LaunchAgentCurrent, Loaded: true}, Runs: !l.Ends}
	return true, nil
}

// Start runs the agent's ng run, unless Fails or Ends says it does not.
func (l *Launchd) Start(_ context.Context, agent ng.LaunchAgent) error {
	l.Calls = append(l.Calls, "start "+agent.Label)
	if !l.Held {
		return errors.New("start with no lock")
	}
	l.Found.Runs = l.Fails == nil && !l.Ends
	return l.Fails
}

// Remove leaves nothing of the agent, unless Fails says it cannot.
func (l *Launchd) Remove(_ context.Context, agent ng.LaunchAgent) error {
	l.Calls = append(l.Calls, "remove "+agent.Label)
	if l.Fails == nil {
		l.Found = ng.LaunchAgentFound{}
	}
	return l.Fails
}

// Installed is Others.
func (l *Launchd) Installed(context.Context) ([]ng.InstalledLaunchAgent, error) {
	return l.Others, l.FindErr
}
