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

var (
	//go:embed overdue.txt
	overdueText string
	//go:embed message_out_of_reach.txt
	outOfReachText string
)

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
	if m.ID <= 0 || !m.Kind.known() || m.SentAt.IsZero() || !IsAgentTarget(m.To) || (m.From != HubSender && !IsAgentTarget(m.From)) {
		return errUnclosed
	}
	return nil
}

// chaseDue reports whether the message's receiver is to be woken for it once more.
func (m UnclosedMessage) chaseDue(now time.Time) bool {
	return m.ChasedAt.IsZero() && now.Sub(m.SentAt) >= chaseAfter
}

// reportDue reports whether the sender and the orchestrator are to be told at now. A receiver that can be woken is chased first, however late,
// and so is one ng is not sure of, until ng saw it so for reportAfter in all: a Docker that is slow after the Mac slept says nothing of the receiver.
// sinceChased is how long ng saw the receiver since it was chased, so that a Mac asleep leaves it time to answer.
// The hub's own messages are never reported, or reports would be reported.
func (m UnclosedMessage) reportDue(receiver Standing, unsure, sinceChased time.Duration, now time.Time) bool {
	switch {
	case m.From == HubSender:
		return false
	case !m.ChasedAt.IsZero() && receiver != StandsGone:
		return sinceChased >= reportAfter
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

// Sighting is a time an ng run saw an agent stand one way without a break. Its JSON is what an ng run leaves for the next one.
type Sighting struct {
	Target   string    `json:"agent"`
	Standing Standing  `json:"standing"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// within is how much of the time lies from since to until.
func (s Sighting) within(since, until time.Time) time.Duration {
	from, to := s.From, s.To
	if from.Before(since) {
		from = since
	}
	if to.After(until) {
		to = until
	}
	return max(0, to.Sub(from))
}

// ChaseSnapshot is what a runner knows when it decides which messages to report, and when it notes how their receivers stand.
type ChaseSnapshot struct {
	Agents   []ListedAgent
	Unclosed []UnclosedMessage
	// Holds is each agent whose wake is held, by its target.
	Holds     map[string]WakeHold
	Sightings []Sighting
	Now       time.Time
}

// WatchReceivers is the snapshot's sightings with what it holds now: how each receiver of an unclosed message among hub's agents stands.
// The time since its last sighting counts as seen only when that is at most gap ago. Each that ended before the oldest message still open to its agent was sent is forgotten.
func WatchReceivers(hub string, found ChaseSnapshot, gap time.Duration) []Sighting {
	oldest := map[string]time.Time{}
	for _, m := range found.Unclosed {
		if since, seen := oldest[m.To]; !seen || m.SentAt.Before(since) {
			oldest[m.To] = m.SentAt
		}
	}
	var sightings []Sighting
	last := map[string]int{}
	for _, sighting := range found.Sightings {
		if since, open := oldest[sighting.Target]; open && !sighting.To.Before(since) {
			last[sighting.Target] = len(sightings)
			sightings = append(sightings, sighting)
		}
	}
	for _, agent := range found.Agents {
		if _, open := oldest[agent.Target]; !open || !agent.Reaches(hub) {
			continue
		}
		now := Sighting{Target: agent.Target, Standing: standingOf(agent, found.Holds), From: found.Now, To: found.Now}
		if at, seen := last[agent.Target]; seen && found.Now.Sub(sightings[at].To) <= gap {
			if sightings[at].Standing == now.Standing {
				sightings[at].To = found.Now
				continue
			}
			now.From = sightings[at].To
		}
		sightings = append(sightings, now)
	}
	return sightings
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
		var unsure, sinceChased time.Duration
		for _, sighting := range found.Sightings {
			if sighting.Target != m.To {
				continue
			}
			seen := sighting.within(m.SentAt, found.Now)
			switch sighting.Standing {
			case StandsStopped:
				report.Stopped += seen
			case StandsBlocked:
				report.Blocked += seen
			case StandsUnsure:
				unsure += seen
			}
			sinceChased += sighting.within(m.ChasedAt, found.Now)
		}
		if m.reportDue(report.Receiver, unsure, sinceChased, found.Now) {
			reports = append(reports, report)
		}
	}
	return reports
}

// ReportTeam is where the hub has the sender and the receiver of a message it reports. One that is gone is in no place.
type ReportTeam struct {
	Sender, Receiver TeamPlace
}

// Notes is what each is told that message was not closed: report, to the sender and the orchestrator of the two, and never to the receiver.
// A sender out of the receiver's reach by now is told alone, and nothing of how the receiver is doing.
func (t ReportTeam) Notes(message HubMessage, report string) ([]HubNote, error) {
	if t.Sender.Target != "" && Unanswerable(t.Sender, t.Receiver) {
		text, err := fill("message_out_of_reach.txt", outOfReachText, map[string]any{"ID": message.ID, "To": message.To}, nil)
		if err != nil {
			return nil, fmt.Errorf("say that message %d was not closed: %w", message.ID, err)
		}
		return []HubNote{{To: t.Sender.Target, Text: strings.TrimSpace(text)}}, nil
	}
	lead := t.Sender.lead()
	if lead == "" {
		lead = t.Receiver.lead()
	}
	var notes []HubNote
	for _, target := range []string{t.Sender.Target, lead} {
		if target != "" && target != message.To && !slices.ContainsFunc(notes, func(n HubNote) bool { return n.To == target }) {
			notes = append(notes, HubNote{To: target, Text: report})
		}
	}
	return notes, nil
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
