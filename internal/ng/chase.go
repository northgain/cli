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
	if m.ID <= 0 || !m.Kind.Known() || m.SentAt.IsZero() || !IsAgentTarget(m.To) || (m.From != HubSender && !IsAgentTarget(m.From)) {
		return errUnclosed
	}
	return nil
}

// ChaseDue reports whether the message's receiver is to be woken for it once more.
func (m UnclosedMessage) ChaseDue(now time.Time) bool {
	return m.ChasedAt.IsZero() && now.Sub(m.SentAt) >= chaseAfter
}

// reportDue reports whether the sender and the orchestrator are to be told at now. A receiver that can be woken is chased first, however late,
// and so is one ng is not sure of, until it has been so for reportAfter: a Docker that is slow after the Mac slept says nothing of the receiver.
// The hub's own messages are never reported, or reports would be reported.
func (m UnclosedMessage) reportDue(receiver Standing, unsure time.Duration, now time.Time) bool {
	switch {
	case m.From == HubSender:
		return false
	case !m.ChasedAt.IsZero():
		return now.Sub(m.ChasedAt) >= reportAfter
	case receiver == StandsReady, receiver == StandsUnsure && unsure < reportAfter:
		return false
	}
	return now.Sub(m.SentAt) >= chaseAfter+reportAfter
}

// Standing is whether an agent can be woken, and what keeps it from it.
type Standing string

// The ways an agent can stand.
const (
	StandsReady   Standing = "ready"
	StandsStopped Standing = "stopped"
	StandsBlocked Standing = "blocked"
	// StandsHeld is an agent that could be woken but for what is on its screen.
	StandsHeld Standing = "held"
	// StandsUnsure is an agent whose status ng could not read, or that it failed to wake.
	StandsUnsure Standing = "unsure"
	// StandsGone is no agent of that name that reaches the hub.
	StandsGone Standing = "gone"
)

func standingOf(agent ListedAgent, holds map[string]WakeHold) Standing {
	hold, held := holds[agent.Target]
	switch {
	case agent.State.Down():
		return StandsStopped
	case agent.State == AgentBlocked:
		return StandsBlocked
	case !agent.canWake() || hold.Reason == HeldByFailure:
		return StandsUnsure
	case held:
		return StandsHeld
	}
	return StandsReady
}

// Away is a time an ng run saw an agent stand one way without a break. Its JSON is what an ng run leaves for the next one.
type Away struct {
	Target   string    `json:"agent"`
	Standing Standing  `json:"standing"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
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

// ChaseSnapshot is what a runner knows when it decides which messages to report, and when it looks at which receivers are away.
type ChaseSnapshot struct {
	Agents   []ListedAgent
	Unclosed []UnclosedMessage
	// Holds is each agent whose wake is held, by its target.
	Holds map[string]WakeHold
	Aways []Away
	Now   time.Time
}

// WatchAway is the snapshot's times away with what it holds now: how long each receiver of an unclosed message to hub's agents is stopped, blocked or not known.
// A time goes on only when ng last saw it at most gap ago. Each that ended before the oldest message still open to its agent was sent is forgotten.
func WatchAway(hub string, found ChaseSnapshot, gap time.Duration) []Away {
	oldest := map[string]time.Time{}
	for _, m := range found.Unclosed {
		if since, seen := oldest[m.To]; !seen || m.SentAt.Before(since) {
			oldest[m.To] = m.SentAt
		}
	}
	var aways []Away
	for _, away := range found.Aways {
		if since, open := oldest[away.Target]; open && !away.To.Before(since) {
			aways = append(aways, away)
		}
	}
	for _, agent := range found.Agents {
		standing := standingOf(agent, found.Holds)
		timed := standing == StandsStopped || standing == StandsBlocked || standing == StandsUnsure
		if _, open := oldest[agent.Target]; !open || !timed || !agent.Reaches(hub) {
			continue
		}
		last := slices.IndexFunc(aways, func(a Away) bool {
			return a.Target == agent.Target && a.Standing == standing && found.Now.Sub(a.To) <= gap
		})
		if last < 0 {
			aways = append(aways, Away{Target: agent.Target, Standing: standing, From: found.Now, To: found.Now})
			continue
		}
		aways[last].To = found.Now
	}
	return aways
}

// Report is a message that its sender and the orchestrator are to be told was not closed, and why that may be.
type Report struct {
	Message  UnclosedMessage
	Receiver Standing
	// Stopped and Blocked are how long ng saw the receiver so since the message was sent.
	Stopped time.Duration
	Blocked time.Duration
	At      time.Time
}

// PlanReports is which messages among agents of the hub whose container is hub are to be reported now.
func PlanReports(hub string, found ChaseSnapshot) []Report {
	var reports []Report
	for _, m := range found.Unclosed {
		report := Report{Message: m, Receiver: StandsGone, At: found.Now}
		if at := slices.IndexFunc(found.Agents, func(a ListedAgent) bool { return a.Target == m.To && a.Reaches(hub) }); at >= 0 {
			report.Receiver = standingOf(found.Agents[at], found.Holds)
		}
		var unsure time.Duration
		for _, away := range found.Aways {
			if away.Target != m.To {
				continue
			}
			switch away.Standing {
			case StandsStopped:
				report.Stopped += away.within(m.SentAt, found.Now)
			case StandsBlocked:
				report.Blocked += away.within(m.SentAt, found.Now)
			case StandsUnsure:
				// Only the last time counts: the receiver was known to stand some way in between.
				unsure = away.To.Sub(away.From)
			}
		}
		if m.reportDue(report.Receiver, unsure, found.Now) {
			reports = append(reports, report)
		}
	}
	return reports
}

// ReportTeam is who the hub knows about a message it reports. An agent it does not know, or that has none, is empty.
type ReportTeam struct {
	// Sender is empty once the sender is gone.
	Sender     string
	SenderRole HubRole
	Receiver   string
	// SenderLead and ReceiverLead are the orchestrators of the two.
	SenderLead   string
	ReceiverLead string
}

// Told is who a report goes to: the sender, and the orchestrator, which is the sender itself, or else the sender's, or else the receiver's.
// The receiver is never told of its own message.
func (t ReportTeam) Told() []string {
	lead := t.SenderLead
	if lead == "" {
		lead = t.ReceiverLead
	}
	if t.SenderRole == RoleOrchestrator {
		lead = t.Sender
	}
	told := []string{t.Sender}
	if lead != t.Sender {
		told = append(told, lead)
	}
	return slices.DeleteFunc(told, func(target string) bool { return target == "" || target == t.Receiver })
}

// Text is what the sender and the orchestrator read. It never holds the message's own text, which is an agent's.
func (r Report) Text() (string, error) {
	m := r.Message
	said := map[string]any{
		"Kind": strings.ToUpper(string(m.Kind[:1])) + string(m.Kind[1:]), "ID": m.ID, "From": m.From, "To": m.To, "Sent": clock(m.SentAt),
		"Closed": "acknowledged", "Waited": inMinutes(r.At.Sub(m.SentAt)), "Read": m.Read, "Away": r.timesAway(), "Gone": r.Receiver == StandsGone, "Now": "", "Chased": "",
	}
	if m.Kind == MessageQuestion {
		said["Closed"] = "answered"
	}
	switch r.Receiver {
	case StandsStopped:
		said["Now"] = stoppedWords
	case StandsBlocked:
		said["Now"] = blockedWords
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

const (
	stoppedWords = "stopped"
	blockedWords = "blocked on the user"
)

func (r Report) timesAway() string {
	var times []string
	if r.Stopped >= time.Minute {
		times = append(times, stoppedWords+" for "+inMinutes(r.Stopped))
	}
	if r.Blocked >= time.Minute {
		times = append(times, blockedWords+" for "+inMinutes(r.Blocked))
	}
	return InWords(times)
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
