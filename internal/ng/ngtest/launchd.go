package ngtest

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Launchd is this Mac's LaunchAgents, and the lock of the ng run that one of them keeps going.
type Launchd struct {
	Found ng.LaunchAgentFound
	// Others is the other builds' LaunchAgents on this Mac.
	Others []ng.InstalledLaunchAgent
	// Fails is why launchd does nothing it is asked to, and Ends means each ng run it starts ends at once.
	Fails error
	Ends  bool
	// FindErr fails every look.
	FindErr error
	Calls   []string
}

// KeptGoing is a Mac whose launchd keeps ng run going.
func KeptGoing() *Launchd {
	return &Launchd{Found: ng.LaunchAgentFound{File: ng.LaunchAgentCurrent, Loaded: true, Runs: true}}
}

// Find reports Found without whether ng run runs, as launchd's adapter does.
func (l *Launchd) Find(context.Context, ng.LaunchAgent) (ng.LaunchAgentFound, error) {
	return ng.LaunchAgentFound{File: l.Found.File, Loaded: l.Found.Loaded}, l.FindErr
}

// RunnerRuns reports whether ng run runs.
func (l *Launchd) RunnerRuns(context.Context, string) (bool, error) { return l.Found.Runs, nil }

// Install writes and loads the agent, whose ng run then runs, unless Fails or Ends says it does not.
func (l *Launchd) Install(_ context.Context, agent ng.LaunchAgent) error {
	l.Calls = append(l.Calls, "install "+agent.Label)
	if l.Fails != nil {
		return l.Fails
	}
	l.Found = ng.LaunchAgentFound{File: ng.LaunchAgentCurrent, Loaded: true, Runs: !l.Ends}
	return nil
}

// Start runs the agent's ng run, unless Fails or Ends says it does not.
func (l *Launchd) Start(_ context.Context, agent ng.LaunchAgent) error {
	l.Calls = append(l.Calls, "start "+agent.Label)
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
