package ng

import (
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// HubSender is who the hub's own messages are from. No agent can have the name.
const HubSender = hubWord

var errUnclosed = errors.New("it named a message ng cannot read")

//go:embed overdue.txt
var overdueText string

const (
	// chaseAfter is how long a message may stay open before its receiver is woken for it again.
	chaseAfter = 15 * time.Minute
	// reportAfter is how long after that it may still stay open before its sender and the orchestrator are told.
	reportAfter = 15 * time.Minute
	// stillAway is how long after ng last saw an agent away it is taken to have been so all along: under two of the runner's looks.
	stillAway = 8 * time.Second
)

// MostUnclosed is how many unclosed messages to one agent the hub tells an ng run of, the oldest first, so that no flood of them makes each change costly.
const MostUnclosed = 50

// UnclosedMessage is a message neither closed nor reported, without its text.
// Its JSON is what the hidden ng hub watch prints for the ng on the Mac.
type UnclosedMessage struct {
	ID     int64          `json:"id"`
	Kind   HubMessageKind `json:"kind"`
	From   string         `json:"from"`
	To     string         `json:"to"`
	SentAt time.Time      `json:"sent_at"`
	// Read means its receiver has listed it.
	Read bool `json:"read"`
	// ChasedAt is when its receiver was woken for it again, and zero while it was not.
	ChasedAt time.Time `json:"chased_at,omitzero"`
}

// Check refuses a message whose parts ng cannot use, since what comes out of the hub's container is checked again on the Mac.
func (m UnclosedMessage) Check() error {
	known := m.Kind == MessagePlain || m.Kind == MessageQuestion || m.Kind == MessageAnswer
	if m.ID <= 0 || !known || m.SentAt.IsZero() || !IsAgentTarget(m.To) || (m.From != HubSender && !IsAgentTarget(m.From)) {
		return errUnclosed
	}
	return nil
}

func (m UnclosedMessage) chaseDue(now time.Time) bool {
	return m.ChasedAt.IsZero() && now.Sub(m.SentAt) >= chaseAfter
}

// reportDue reports whether the sender and the orchestrator are to be told at now. A receiver that can be woken is chased first, however late,
// so a message is not reported at once after a time in which no ng run ran. The hub's own messages never are, or reports would be reported.
func (m UnclosedMessage) reportDue(canWake bool, now time.Time) bool {
	switch {
	case m.From == HubSender:
		return false
	case !m.ChasedAt.IsZero():
		return now.Sub(m.ChasedAt) >= reportAfter
	}
	return !canWake && now.Sub(m.SentAt) >= chaseAfter+reportAfter
}

// Away is a time ng saw an agent stopped or blocked, so that it could not be woken. Its JSON is what an ng run leaves for the next one.
type Away struct {
	Target string     `json:"agent"`
	State  AgentState `json:"state"`
	From   time.Time  `json:"from"`
	To     time.Time  `json:"to"`
}

// within is how much of the time lies from since to until.
func (a Away) within(since, until time.Time) time.Duration {
	from, to := a.From, a.To
	if from.Before(since) {
		from = since
	}
	if to.After(until) {
		to = until
	}
	return max(0, to.Sub(from))
}

// WatchAway is before with what a look at now found: how long each receiver of an unclosed message to hub's agents is away.
// It forgets every time that ended before the oldest message still open to its agent was sent.
func WatchAway(hub string, before []Away, agents []ListedAgent, unclosed []UnclosedMessage, now time.Time) []Away {
	oldest := map[string]time.Time{}
	for _, m := range unclosed {
		if since, found := oldest[m.To]; !found || m.SentAt.Before(since) {
			oldest[m.To] = m.SentAt
		}
	}
	var aways []Away
	for _, away := range before {
		if since, found := oldest[away.Target]; found && !away.To.Before(since) {
			aways = append(aways, away)
		}
	}
	for _, agent := range agents {
		state, away := agent.State.away()
		if _, found := oldest[agent.Target]; !found || !away || !agent.Reaches(hub) {
			continue
		}
		last := slices.IndexFunc(aways, func(a Away) bool {
			return a.Target == agent.Target && a.State == state && now.Sub(a.To) <= stillAway
		})
		if last < 0 {
			aways = append(aways, Away{Target: agent.Target, State: state, From: now, To: now})
			continue
		}
		aways[last].To = now
	}
	return aways
}

// away is whether an agent in this state is stopped, by itself or not, or blocked.
func (s AgentState) away() (AgentState, bool) {
	switch s {
	case AgentStopped, AgentFailed:
		return AgentStopped, true
	case AgentBlocked:
		return AgentBlocked, true
	}
	return "", false
}

// ReportSnapshot is what a runner knows when it decides which messages to report.
type ReportSnapshot struct {
	Agents   []ListedAgent
	Unclosed []UnclosedMessage
	// Holds is each agent whose wake is held, by its target.
	Holds map[string]WakeHold
	Aways []Away
	Now   time.Time
}

// Report is a message that its sender and the orchestrator are to be told was not closed, and why that may be.
type Report struct {
	Message UnclosedMessage
	// Receiver is what the receiver is doing, and empty when no agent of that name reaches the hub.
	Receiver AgentState
	// Stopped and Blocked are how long ng saw the receiver so since the message was sent.
	Stopped time.Duration
	Blocked time.Duration
	At      time.Time
}

// PlanReports is which messages among agents of the hub whose container is hub are to be reported now.
func PlanReports(hub string, found ReportSnapshot) []Report {
	var reports []Report
	for _, m := range found.Unclosed {
		report := Report{Message: m, At: found.Now}
		canWake := false
		if at := slices.IndexFunc(found.Agents, func(a ListedAgent) bool { return a.Target == m.To && a.Reaches(hub) }); at >= 0 {
			_, held := found.Holds[m.To]
			report.Receiver = found.Agents[at].State
			canWake = !held && found.Agents[at].canWake()
		}
		if !m.reportDue(canWake, found.Now) {
			continue
		}
		for _, away := range found.Aways {
			switch {
			case away.Target != m.To:
			case away.State == AgentStopped:
				report.Stopped += away.within(m.SentAt, found.Now)
			default:
				report.Blocked += away.within(m.SentAt, found.Now)
			}
		}
		reports = append(reports, report)
	}
	return reports
}

// Text is what the sender and the orchestrator read. It never holds the message's own text, which is an agent's.
func (r Report) Text() (string, error) {
	m := r.Message
	said := map[string]any{
		"Kind": strings.ToUpper(string(m.Kind[:1])) + string(m.Kind[1:]), "ID": m.ID, "From": m.From, "To": m.To, "Sent": clock(m.SentAt),
		"Closed": "acknowledged", "Waited": inMinutes(r.At.Sub(m.SentAt)), "Read": m.Read, "Away": r.away(), "Gone": r.Receiver == "", "Now": "", "Chased": "",
	}
	if m.Kind == MessageQuestion {
		said["Closed"] = "answered"
	}
	if state, away := r.Receiver.away(); away {
		said["Now"] = awayWords(state)
	}
	if !m.ChasedAt.IsZero() {
		said["Chased"] = clock(m.ChasedAt)
	}
	text, err := fill("overdue.txt", overdueText, said, nil)
	if err != nil {
		return "", fmt.Errorf("say that message %d was not closed: %w", m.ID, err)
	}
	return strings.TrimSpace(text), nil
}

func (r Report) away() string {
	var times []string
	if r.Stopped >= time.Minute {
		times = append(times, awayWords(AgentStopped)+" for "+inMinutes(r.Stopped))
	}
	if r.Blocked >= time.Minute {
		times = append(times, awayWords(AgentBlocked)+" for "+inMinutes(r.Blocked))
	}
	return InWords(times)
}

func awayWords(state AgentState) string {
	if state == AgentBlocked {
		return "blocked on the user"
	}
	return "stopped"
}

func clock(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func inMinutes(d time.Duration) string {
	if minutes := int(d.Minutes()); minutes != 1 {
		return fmt.Sprintf("%d minutes", minutes)
	}
	return "1 minute"
}
