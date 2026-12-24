package screen

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// agentsMsg is every agent as it was at a time.
type agentsMsg struct {
	agent.WatchUpdate
	at time.Time
}

// lastLinesMsg is the end of one agent's session.
type lastLinesMsg struct {
	target string
	lines  []string
}

// pane is one of the two lists of agents.
type pane int

const (
	workersPane pane = iota
	othersPane
	panes
)

// model is all the screen shows. Nothing in it waits: what is slow runs in a command and comes back as a message.
type model struct {
	theme theme
	// lastLines reads the end of an agent's session.
	lastLines     func(ng.Agent) tea.Cmd
	width, height int
	// seen is false until the first list came.
	seen    bool
	at      time.Time
	problem *ng.Diagnostic
	// rows are the agents in the order they are drawn, the workers first.
	rows []ng.ListedAgent
	// selected is the target of the selected agent, and index the row it was on when it was last listed.
	selected string
	index    int
	// marks is the agent each pane had selected when it was left.
	marks [panes]string
	ends  lastLinesMsg
	help  bool
	note  string
}

func newModel(lastLines func(ng.Agent) tea.Cmd) model {
	return model{theme: newTheme(), lastLines: lastLines}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case agentsMsg:
		m.seen, m.at, m.problem, m.rows = true, msg.at, msg.Problem, arrange(msg.Agents)
		// While Docker does not answer the selection waits for its agent to come back.
		if m.problem == nil {
			m = m.reselect()
		}
		return m, m.readEnd()
	case lastLinesMsg:
		if msg.target == m.selected {
			m.ends = msg
		}
	case tea.KeyPressMsg:
		return m.press(msg.String())
	}
	return m, nil
}

func (m model) press(key string) (tea.Model, tea.Cmd) {
	m.note = ""
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.help = !m.help
		return m, nil
	case "esc":
		m.help = false
		return m, nil
	}
	if m.help {
		return m, nil
	}
	at, found := m.current()
	if !found {
		return m, nil
	}
	switch key {
	case "down", "j":
		return m.choose(min(m.index+1, len(m.rows)-1))
	case "up", "k":
		return m.choose(max(m.index-1, 0))
	case "1":
		return m.jump(workersPane)
	case "2":
		return m.jump(othersPane)
	case "enter":
		m.note = "Not here yet. Run: ng attach " + at.Target
		if !at.State.Runs() {
			m.note = at.Target + " does not run. Run: " + at.StartCommand()
		}
	}
	return m, nil
}

// jump selects the agent the pane had when it was left, or its first.
func (m model) jump(to pane) (tea.Model, tea.Cmd) {
	in := func(a ng.ListedAgent) bool { return paneOf(a) == to }
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return in(a) && a.Target == m.marks[to] })
	if at < 0 {
		at = slices.IndexFunc(m.rows, in)
	}
	if at < 0 || paneOf(m.rows[m.index]) == to {
		return m, nil
	}
	return m.choose(at)
}

func (m model) choose(index int) (tea.Model, tea.Cmd) {
	if index == m.index {
		return m, nil
	}
	m.marks[m.focused()] = m.selected
	m.index, m.selected, m.ends = index, m.rows[index].Target, lastLinesMsg{}
	return m, m.readEnd()
}

// reselect keeps the selected agent selected wherever it is now, or takes the one in its place when it is gone.
func (m model) reselect() model {
	if len(m.rows) == 0 {
		m.selected, m.index = "", 0
		return m
	}
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return a.Target == m.selected })
	if at < 0 {
		at = min(m.index, len(m.rows)-1)
	}
	m.index, m.selected = at, m.rows[at].Target
	return m
}

// current is the selected agent, and false when there is none to select.
func (m model) current() (ng.ListedAgent, bool) {
	if m.index >= len(m.rows) {
		return ng.ListedAgent{}, false
	}
	return m.rows[m.index], true
}

func (m model) focused() pane {
	at, found := m.current()
	if !found {
		return workersPane
	}
	return paneOf(at)
}

// readEnd reads the end of the selected agent's session when it is blocked, for whoever is about to answer it.
func (m model) readEnd() tea.Cmd {
	at, found := m.current()
	if !found || at.State != ng.AgentBlocked {
		return nil
	}
	return m.lastLines(at.Agent)
}

// arrange orders agents as they are drawn: those that clone a repo, by repo, then the others. A status never decides, so no row moves with one.
func arrange(agents []ng.ListedAgent) []ng.ListedAgent {
	rows := slices.Clone(agents)
	slices.SortStableFunc(rows, func(a, b ng.ListedAgent) int {
		if paneOf(a) != paneOf(b) {
			return int(paneOf(a) - paneOf(b))
		}
		return strings.Compare(a.Checkout.Repo.Name, b.Checkout.Repo.Name)
	})
	return rows
}

func paneOf(a ng.ListedAgent) pane {
	if a.Checkout.Repo.Name == "" {
		return othersPane
	}
	return workersPane
}

// inPane is the pane's part of rows, and where in rows it starts.
func (m model) inPane(p pane) (rows []ng.ListedAgent, from int) {
	first := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return paneOf(a) == othersPane })
	if first < 0 {
		first = len(m.rows)
	}
	if p == workersPane {
		return m.rows[:first], 0
	}
	return m.rows[first:], first
}
