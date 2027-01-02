package ng

import (
	_ "embed"
	"slices"
	"strings"
	"time"
)

//go:embed wake.txt
var wakeLine string

// WakeLine is all ng ever types to wake an agent: one fixed line, never the message's text.
func WakeLine() string {
	return strings.TrimSpace(wakeLine)
}

// Wakeable reports whether an agent in this state may be typed to: a blocked one would take enter as its answer,
// and one whose harness has not said what it is doing may be blocked.
func (s AgentState) Wakeable() bool {
	switch s {
	case AgentWorking, AgentWaiting, AgentDone:
		return true
	}
	return false
}

// atRest reports whether no turn is under way, so a question that would take ng's line is not expected.
func (s AgentState) atRest() bool { return s == AgentWaiting || s == AgentDone }

// CanSetAside reports whether what prompt holds can be set aside while the agent, in state, is woken. A working agent's cannot, since its question could take the line,
// nor can one of a harness that draws full screen, where a menu can hide that the stash is taken.
func (a Agent) CanSetAside(state AgentState, pane Pane, prompt Prompt) bool {
	return a.StashKey != "" && state.atRest() && !pane.FullScreen && prompt.StashFree()
}

// PendingMessages is an agent with open messages that it has not read.
// Its JSON is what the hidden ng hub watch prints for the ng on the Mac.
type PendingMessages struct {
	Target string `json:"agent"`
	// Newest is the ID of the newest of them, so waking for it covers them all.
	Newest int64 `json:"newest"`
	// WokenAt is when it was last woken for that one, and zero when it never was.
	WokenAt time.Time `json:"woken_at,omitzero"`
}

// WakeFor is the messages an agent is woken for, each by the ID of the newest: those it has not read, and those it did not close in time. A 0 is none.
type WakeFor struct {
	Newest int64
	Chased int64
}

func (w WakeFor) covers(other WakeFor) bool {
	return w.Newest >= other.Newest && w.Chased >= other.Chased
}

// Woken is the last wake of an agent, and when it was.
type Woken struct {
	// Created is when the agent's container was made, since an agent made again under the same name was never woken.
	Created time.Time
	// Untold is what it was for while the hub was not told of the wake, and empty once it was.
	Untold WakeFor
	At     time.Time
}

// afterWake is how long an agent just woken is given to read its inbox, which holds any message sent since.
const afterWake = 10 * time.Second

// Wake is an agent to wake, and the messages it is for.
type Wake struct {
	Agent ListedAgent
	WakeFor
	// Sent means the agent was woken for them already, and only the hub was not told.
	Sent bool
}

// WakeSnapshot is what a runner knows when it decides which agents to wake.
type WakeSnapshot struct {
	Agents  []ListedAgent
	Pending []PendingMessages
	// Unclosed is the messages neither closed nor reported, oldest first.
	Unclosed []UnclosedMessage
	// Woken is the last wake of each agent, by its target.
	Woken map[string]Woken
	Now   time.Time
}

// PlanWakes is which agents of the hub whose container is hub are to be woken now: for messages they have not read, and once more for each not closed in time.
// An agent that does not run is left until it does, and one that was started again since a wake, before it read its messages, lost that wake and gets another.
func PlanWakes(hub string, found WakeSnapshot) []Wake {
	var wakes []Wake
	for _, agent := range found.Agents {
		if !agent.Reaches(hub) {
			continue
		}
		wake := Wake{Agent: agent, WakeFor: found.dueTo(agent)}
		last, woken := found.Woken[agent.Target]
		woken = woken && last.Created.Equal(agent.Created) && !agent.Started.After(last.At)
		switch {
		case wake.WakeFor == WakeFor{}:
		case woken && last.Untold.covers(wake.WakeFor):
			wake.Sent = true
			wakes = append(wakes, wake)
		case woken && found.Now.Sub(last.At) < afterWake:
		case agent.canWake():
			wakes = append(wakes, wake)
		}
	}
	return wakes
}

func (s WakeSnapshot) dueTo(agent ListedAgent) WakeFor {
	var due WakeFor
	for _, pending := range s.Pending {
		if pending.Target == agent.Target && (pending.WokenAt.IsZero() || agent.Started.After(pending.WokenAt)) {
			due.Newest = pending.Newest
		}
	}
	for _, m := range s.Unclosed {
		if m.To == agent.Target && m.chaseDue(s.Now) {
			due.Chased = max(due.Chased, m.ID)
		}
	}
	return due
}

// StillDue reports whether the agent named target has a message it has not read, or is to be woken for one once more, so that a wake under way for it goes on.
func (s WakeSnapshot) StillDue(target string) bool {
	return slices.ContainsFunc(s.Pending, func(p PendingMessages) bool { return p.Target == target }) ||
		slices.ContainsFunc(s.Unclosed, func(m UnclosedMessage) bool { return m.To == target && m.chaseDue(s.Now) })
}

func (l ListedAgent) canWake() bool {
	return l.Unread == nil && l.State.Wakeable()
}

// Pane is where an agent's terminal stands. Mark changes with what is typed to the agent and with what its harness signals,
// so a key can be sent only while nothing changed since ng looked.
type Pane struct {
	Mark string
	// Scrolled means the terminal shows its history, where keys do not reach the harness, and Attached that someone is attached to it.
	Scrolled bool
	Attached bool
	// FullScreen means the harness draws on the terminal's alternate screen.
	FullScreen bool
	// Idle is how long ago someone last pressed a key in it. A harness that is busy shows a key only later.
	Idle time.Duration
}

// Keys is what ng types into an agent's terminal: text as it is, or a key pressed some times.
type Keys struct {
	Text  string
	Key   Key
	Times int
}

// Key is a key of a keyboard, by tmux's name for it.
type Key string

// The keys ng presses.
const (
	KeyEnter     Key = "Enter"
	KeyBackspace Key = "BSpace"
	// KeyStash is LeaveKey, which the screen never passes on, so a user there cannot press it.
	KeyStash Key = "C-]"
)

// HoldReason is why ng does not wake an agent that could be woken.
type HoldReason string

// The reasons an agent's wake is held.
const (
	// HeldByDraft is text in the prompt that was not sent, which a wake would send.
	HeldByDraft HoldReason = "draft"
	// HeldByUnknown is a prompt ng cannot find on the agent's screen.
	HeldByUnknown HoldReason = "unknown-prompt"
	// HeldByReading is someone attached who scrolled back.
	HeldByReading HoldReason = "reading-back"
	// HeldByFailure is a wake that failed, which the runner's own output says more of.
	HeldByFailure HoldReason = "failed"
)

// WakeHold is an agent with a message that ng does not wake yet, and why.
// Its JSON is what the runner leaves for ng ls and the screen. It never holds what is in the prompt.
type WakeHold struct {
	Target  string     `json:"agent"`
	Created time.Time  `json:"created"`
	Reason  HoldReason `json:"reason"`
	Since   time.Time  `json:"since"`
}

// diagnostic says why agent is not woken, and what lets it be.
// log is where an ng run that launchd keeps going prints, and is empty when that is not known.
func (h WakeHold) diagnostic(agent Agent, log string) Diagnostic {
	held := Diagnostic{Severity: SeverityWarning, Reason: ReasonWakeFailed, Summary: agent.Named() + " has a message it was not woken for", Fix: agent.AttachCommand()}
	switch h.Reason {
	case HeldByDraft:
		held.Reason = ReasonUnsentText
		held.Detail = "Its prompt holds text that was not sent. ng wakes it once that text is sent or cleared."
		if agent.StashKey != "" {
			held.Detail += " It may do so sooner: it can set most text aside once the agent's turn is over and no one is typing, unless the harness draws full screen."
		}
	case HeldByReading:
		held.Reason = ReasonScrolledBack
		held.Detail = "Someone attached to it scrolled back. ng wakes it once they are back at the end."
	case HeldByUnknown:
		held.Reason = ReasonPromptNotFound
		held.Detail = "ng cannot find its prompt on its screen, as when a menu is open. ng wakes it once the prompt shows."
	case HeldByFailure:
		held.Detail = "ng run could not wake it, and tries again. What ng run prints says why"
		if log != "" {
			held.Detail += ": look in its terminal, or in " + log + " when launchd started it"
		}
		held.Detail += "."
	}
	return held
}

// RunnerState is whether ng run runs for this ng's hub.
type RunnerState string

// The states ng run can be in.
const (
	RunnerUnknown RunnerState = "unknown"
	RunnerRunning RunnerState = "running"
	RunnerMissing RunnerState = "not-running"
)

// RunnerFound is what this Mac holds of a hub's runner: whether one runs, and the holds of one that does.
type RunnerFound struct {
	State RunnerState
	Holds []WakeHold
	// Log is where an ng run that launchd keeps going prints.
	Log string
	// Err is why ng could not tell whether one runs, or what one that runs holds.
	Err error
}

// WakingReport is whether a message wakes an agent: how the hub and its runner stand, and which agents are held.
type WakingReport struct {
	Hub    HubState
	Runner RunnerState
	// Problems are what keeps agents from being woken, each with its fix, and are empty while no agent was made to reach the hub.
	Problems []Diagnostic
	// Held is each agent held, by its target.
	Held map[string]Diagnostic
}

// ReportWaking is how waking stands for the agents of this hub, from its report and what was found of its runner.
func ReportWaking(hub HubReport, found RunnerFound, agents []ListedAgent) WakingReport {
	report := WakingReport{Hub: hub.State, Runner: found.State, Held: heldAmong(agents, hub.Container, found)}
	if !slices.ContainsFunc(agents, func(a ListedAgent) bool { return a.Reaches(hub.Container) }) {
		return report
	}
	if hub.Problem != nil {
		report.Problems = append(report.Problems, *hub.Problem)
	}
	switch {
	case found.State == RunnerMissing:
		report.Problems = append(report.Problems, Diagnostic{
			Severity: SeverityWarning, Reason: ReasonNotRunning,
			Summary: "ng run is not running, so a message wakes no agent",
			Detail:  "Agents work on, and messages wait in the hub.",
			Fix:     "ng setup",
		})
	case found.Err != nil:
		summary := "ng could not tell whether ng run is running"
		if found.State == RunnerRunning {
			summary = "ng could not tell which agents ng run has not woken yet"
		}
		report.Problems = append(report.Problems, Diagnostic{Severity: SeverityWarning, Reason: ReasonCheckFailed, Summary: summary, Detail: found.Err.Error()})
	}
	return report
}

// heldAmong leaves out a hold of an agent that is gone, was made again, or can no longer be woken, since the runner may not have seen that yet.
func heldAmong(agents []ListedAgent, hub string, found RunnerFound) map[string]Diagnostic {
	held := map[string]Diagnostic{}
	for _, hold := range found.Holds {
		for _, agent := range agents {
			if agent.Target == hold.Target && agent.Created.Equal(hold.Created) && agent.Reaches(hub) && agent.State.Wakeable() {
				held[agent.Target] = hold.diagnostic(agent.Agent, found.Log)
			}
		}
	}
	return held
}

// Same reports whether f says the same of the runner as other.
func (f RunnerFound) Same(other RunnerFound) bool {
	return f.State == other.State && slices.Equal(f.Holds, other.Holds) && (f.Err == nil) == (other.Err == nil)
}
