package screen

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

type agentsMsg struct {
	agent.WatchUpdate
	at time.Time
}

type lastLinesMsg struct {
	target string
	// doing is what the agent was doing when they were read, so an answered question's lines are never shown under the next one.
	doing ng.Activity
	lines []string
}

type pane int

const (
	workersPane pane = iota
	othersPane
	panes
)

// model is all the screen shows. Nothing in it waits: what is slow runs in a command and comes back as a message.
type model struct {
	theme         theme
	lastLines     func(ng.ListedAgent) tea.Cmd
	width, height int
	seen          bool
	at            time.Time
	problem       *ng.Diagnostic
	rows          []ng.ListedAgent
	// selected is the target of the selected agent, and index the row it was on when it was last listed.
	selected string
	index    int
	// leftOn is the agent each pane had selected when it was left.
	leftOn [panes]string
	// lastRead is empty unless it is of the selected agent as it is now, and asked is the read that has not answered yet.
	lastRead, asked lastLinesMsg
	help            bool
	note            string
}

func newModel(lastLines func(ng.ListedAgent) tea.Cmd) model {
	return model{theme: newTheme(), lastLines: lastLines}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if len(m.lastRead.lines) > 0 {
			return m, nil
		}
		return m.readLastLines()
	case agentsMsg:
		m.seen, m.at, m.problem, m.rows = true, msg.at, msg.Problem, arrange(msg.Agents)
		// While Docker does not answer the selection waits for its agent to come back.
		if m.problem == nil {
			m = m.reselect()
		}
		if at, found := m.current(); found && !m.lastRead.of(at) {
			m.lastRead = lastLinesMsg{}
		}
		return m.readLastLines()
	case lastLinesMsg:
		if msg.target == m.asked.target && msg.doing == m.asked.doing {
			m.asked = lastLinesMsg{}
		}
		if at, found := m.current(); found && msg.of(at) {
			m.lastRead = msg
		}
	case tea.KeyPressMsg:
		return m.press(msg.String())
	}
	return m, nil
}

func (m model) press(key string) (tea.Model, tea.Cmd) {
	m.note = ""
	switch key {
	case "q":
		return m, tea.Quit
	case "ctrl+c":
		return m, tea.Interrupt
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
		m.note = enterOn(at).note()
	}
	return m, nil
}

func (m model) jump(to pane) (tea.Model, tea.Cmd) {
	in := func(a ng.ListedAgent) bool { return paneOf(a) == to }
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return in(a) && a.Target == m.leftOn[to] })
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
	m.leftOn[m.focused()] = m.selected
	m.index, m.selected, m.lastRead = index, m.rows[index].Target, lastLinesMsg{}
	return m.readLastLines()
}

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

// readLastLines reads the session of only a blocked agent, for whoever is about to answer it.
func (m model) readLastLines() (tea.Model, tea.Cmd) {
	at, found := m.current()
	if !found || at.State != ng.AgentBlocked || !m.beside() || m.asked.of(at) {
		return m, nil
	}
	m.asked = lastLinesMsg{target: at.Target, doing: at.Activity}
	return m, m.lastLines(at)
}

func (l lastLinesMsg) of(a ng.ListedAgent) bool {
	return l.target == a.Target && l.doing == a.Activity
}

// next is what the user can do about an agent with enter. Until a session opens on the screen, that is a command to run.
type next struct {
	does, command string
	// refused is why the agent cannot be attached to, and is empty when it can.
	refused string
}

func enterOn(a ng.ListedAgent) next {
	if refused := a.AttachRefused(a.State); refused != nil {
		if refused.Fix == "" {
			return next{refused: refused.Detail + ": " + refused.Summary}
		}
		return next{does: "start", command: refused.Fix, refused: refused.Summary}
	}
	if a.State == ng.AgentBlocked && a.BlockedOn == ng.BlockedOnQuestion {
		return next{does: "answer", command: a.AttachCommand()}
	}
	return next{does: "attach", command: a.AttachCommand()}
}

// note has the command near its start, since a narrow window cuts the end off.
func (n next) note() string {
	if n.command == "" {
		return n.refused
	}
	return "Run " + n.command + " in another terminal to " + n.does + "."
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
	if !a.HasRepo() {
		return othersPane
	}
	return workersPane
}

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
