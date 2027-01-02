package ng

import (
	"fmt"
	"slices"
)

// HubWorker is a worker the hub knows, and the orchestrator that has it.
// Its JSON is what the hidden ng hub watch prints for the ng on the Mac.
type HubWorker struct {
	HubAgent
	Orchestrator string `json:"orchestrator"`
}

// TeamPlace is where the hub has an agent: its role, and its orchestrator when it is a worker that has one.
type TeamPlace struct {
	Target       string
	Role         HubRole
	Orchestrator string
}

func (p TeamPlace) lead() string {
	if p.Role == RoleOrchestrator {
		return p.Target
	}
	return p.Orchestrator
}

// Reaches reports whether p and other are two of one team: an orchestrator and its workers. It is the same either way round.
func (p TeamPlace) Reaches(other TeamPlace) bool {
	return p.Target != other.Target && p.lead() != "" && p.lead() == other.lead()
}

// Unanswerable reports whether a question from asker can no longer be answered. An asker or a receiver that is gone is in no place.
// One whose receiver alone is gone may still be answered, by an agent made again under its name.
func Unanswerable(asker, receiver TeamPlace) bool {
	return asker.Target == "" || receiver.Target != "" && !asker.Reaches(receiver)
}

// TeamWorker is one worker of an orchestrator, and how it is doing.
type TeamWorker struct {
	Target string
	// Listed is nil for one whose container is gone, or was made again since and is not the orchestrator's.
	Listed *ListedAgent
}

// TeamOf is each worker of orchestrator among known, in known's order, as found among agents.
func TeamOf(orchestrator string, known []HubWorker, agents []ListedAgent) []TeamWorker {
	var team []TeamWorker
	for _, worker := range known {
		if worker.Orchestrator != orchestrator {
			continue
		}
		one := TeamWorker{Target: worker.Target}
		if at := slices.IndexFunc(agents, func(a ListedAgent) bool { return a.HubAgent() == worker.HubAgent }); at >= 0 {
			one.Listed = &agents[at]
		}
		team = append(team, one)
	}
	return team
}

// TeamCount is how many workers an orchestrator has, and how many of them are in each state its row names.
type TeamCount struct {
	Workers, Working, Blocked, Done int
}

// Words is the count as an orchestrator's row says it, every state each time so the numbers stay in one place.
func (c TeamCount) Words() string {
	if c.Workers == 0 {
		return "No workers yet"
	}
	return fmt.Sprintf("%d working, %d blocked, %d done", c.Working, c.Blocked, c.Done)
}

// CountTeam counts the workers of a team. One that is stopped, or waits for its first work, is only among Workers.
func CountTeam(team []TeamWorker) TeamCount {
	count := TeamCount{Workers: len(team)}
	for _, worker := range team {
		if worker.Listed == nil {
			continue
		}
		switch worker.Listed.State {
		case AgentWorking:
			count.Working++
		case AgentBlocked:
			count.Blocked++
		case AgentDone:
			count.Done++
		}
	}
	return count
}

const mostBranch = 200

// TeamShown is every worker of an orchestrator, and how many more may start.
type TeamShown struct {
	Workers []WorkerShown `json:"workers"`
	// Left is how many more workers it has, past what an answer holds.
	Left int `json:"left,omitempty"`
	// MayStart is nil when ng could not tell.
	MayStart *int `json:"may_start,omitempty"`
}

// WorkerShown is how one worker is doing, for its orchestrator.
type WorkerShown struct {
	Worker string     `json:"worker"`
	State  AgentState `json:"state"`
	// BlockedOn and Message are empty unless it is blocked.
	BlockedOn BlockedOn `json:"blocked_on,omitempty"`
	Message   string    `json:"message,omitempty"`
	// Ticket and Title are empty for a worker on a name.
	Ticket string       `json:"ticket,omitempty"`
	Title  string       `json:"title,omitempty"`
	Repos  []WorkerRepo `json:"repos,omitempty"`
	// Unread says what ng could not read of it, and is empty when it could.
	Unread string `json:"unread,omitempty"`
}

// WorkerRepo is a repo a worker clones, and what it has checked out there.
type WorkerRepo struct {
	Repo string `json:"repo"`
	CloneHead
	Unread string `json:"unread,omitempty"`
}

// Shown is how the worker is doing, with the question or error it is blocked on and what its repos have checked out, each of secrets replaced.
func (w TeamWorker) Shown(repos []WorkerRepo, secrets []Secret) WorkerShown {
	shown := w.withoutItsWords()
	if w.Listed == nil {
		return shown
	}
	shown.Message = Redact(w.Listed.Message, secrets)
	for _, repo := range repos {
		repo.Branch = CutLine(Redact(repo.Branch, secrets), mostBranch)
		shown.Repos = append(shown.Repos, repo)
	}
	return shown
}

// ShownUnread is how a worker is doing whose secrets are not known, so nothing it chose the words of is in it.
func (w TeamWorker) ShownUnread() WorkerShown {
	shown := w.withoutItsWords()
	shown.Unread = "ng could not read what it is blocked on, nor its branches"
	return shown
}

func (w TeamWorker) withoutItsWords() WorkerShown {
	if w.Listed == nil {
		return WorkerShown{Worker: w.Target, State: AgentGone}
	}
	shown := WorkerShown{Worker: w.Target, State: w.Listed.State, BlockedOn: w.Listed.BlockedOn, Title: w.Listed.TicketTitle}
	if ticket, on := w.Listed.Ticket(); on {
		shown.Ticket = ticket.String()
	}
	if w.Listed.Unread != nil {
		shown.Unread = w.Listed.Unread.Summary
	}
	return shown
}

func (t TeamShown) short() TeamShown {
	workers := t.Workers
	t = fitted(mostMessage, mostRead, func(most int) TeamShown {
		t.Workers = make([]WorkerShown, 0, len(workers))
		for _, worker := range workers {
			// Never cut to nothing, which would read as a worker that asks nothing.
			worker.Message = cutTo(worker.Message, max(most, 1))
			t.Workers = append(t.Workers, worker)
		}
		return t
	})
	for len(encoded(t)) > mostRead && len(t.Workers) > 0 {
		t.Workers, t.Left = t.Workers[:len(t.Workers)-1], t.Left+1
	}
	return t
}
