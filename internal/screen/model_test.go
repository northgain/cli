package screen

import (
	"errors"
	"fmt"
	"image"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

func TestDraw_SmallestWindowHoldsEveryListWithTheQuestionUnderItsRow(t *testing.T) {
	m := shown(t, 80, 24, someAgents(t)...)

	want := strings.TrimPrefix(`
  ng  Workers                             ?  1 blocked   docker ●  hub ○  run ○
╭ [0] Orchestrators (0) ───────────────────────────────────────────────────────╮
│ None yet. Press N to start one.                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
╭ [1] Workers (4) ─────────────────────────────────────────────────────────────╮
│ northgain/cli                                                              3 │
│ ▸  ● ng-125                                                                  │
│    ✓ ng-135                                                                  │
│    ?  ng-94                                                                  │
│       Should I drop support for 256-colour terminals?                        │
│ northgain/monorepo                                                         1 │
│    ✗ api-42                                                                  │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
╭ [2] Other agents (2) ────────────────────────────────────────────────────────╮
│    ○ standards                                                       griller │
│    ■ ui-ideas                                                     researcher │
╰──────────────────────────────────────────────────────────────────────────────╯
 ↑↓/jk move  enter attach  S stop  X remove  N new  ? help  q quit`, "\n")
	if got := text(m); got != want {
		t.Errorf("the screen is\n%s\nwant\n%s", got, want)
	}
}

func TestDraw_AnAgentsKindDecidesItsPanel(t *testing.T) {
	cli := ng.Repo{Name: "github.com/northgain/cli"}
	working := ng.Activity{State: ng.AgentWorking}

	got := text(shown(t, 80, 24, listed("ideas", "griller", ng.Repo{}, working), listed("ng-190", ng.OrchestratorKind, cli, working), listed("ng-7", "researcher", cli, working), listed("qa-one", "worker", ng.Repo{}, working), listed("ng-125", "worker", cli, working)))

	for _, want := range []string{
		`\[0\] Orchestrators \(1\) .*\n│ ▸  ● ng-190 +│\n╰`,
		`\[1\] Workers \(2\) .*\n│ northgain/cli +1 │\n│    ● ng-125 +│\n│ No repo +1 │\n│    ● qa-one +│\n`,
		`\[2\] Other agents \(2\) .*\n│    ● ideas +griller │\n│    ● ng-7 +researcher │\n`,
	} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("the screen does not match %s:\n%s", want, got)
		}
	}
}

func TestDraw_AnOrchestratorsRowCountsItsWorkersByState(t *testing.T) {
	tokenOf := func(target string) ng.TokenHash { return ng.HashToken(ng.NewSecret(target)) }
	on := func(target, kind string, state ng.AgentState) ng.ListedAgent {
		a := listed(target, kind, ng.Repo{}, ng.Activity{State: state})
		a.Hub, a.HubToken = "ng-hub", tokenOf(target)
		return a
	}
	lead, other := on("lead", ng.OrchestratorKind, ng.AgentWorking), on("other", ng.OrchestratorKind, ng.AgentWaiting)
	lead.TicketTitle = "Split it"
	agents := []ng.ListedAgent{
		lead, other, on("a", "worker", ng.AgentWorking), on("b", "worker", ng.AgentWorking), on("c", "worker", ng.AgentBlocked),
		on("d", "worker", ng.AgentDone), on("e", "worker", ng.AgentStopped), on("users", "worker", ng.AgentWorking),
	}
	var workers []ng.HubWorker
	for _, a := range agents[2:7] {
		workers = append(workers, ng.HubWorker{HubAgent: a.HubAgent(), Orchestrator: "lead"})
	}
	tests := []struct {
		name    string
		workers []ng.HubWorker
		known   bool
		want    string
	}{
		{name: "some and none", workers: workers, known: true, want: `│    ● lead · Split it +│\n│ +2 working, 1 blocked, 1 done +│\n│    ○ other +│\n│ +No workers yet +│\n╰`},
		{name: "while the hub does not say whose they are", want: `│    ● lead · Split it +│\n│    ○ other +│\n╰`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := update(t, sized(t, 80, 24), agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: agents, Workers: tt.workers, WorkersKnown: tt.known}})

			if got := text(m); !regexp.MustCompile(tt.want).MatchString(got) {
				t.Errorf("the screen does not match %s:\n%s", tt.want, got)
			}
		})
	}
}

func TestDraw_ARepoIsOneGroupWhateverItsCapitals(t *testing.T) {
	on := func(target, repo string) ng.ListedAgent {
		return listed(target, "worker", ng.Repo{Name: "github.com/" + repo}, ng.Activity{State: ng.AgentWorking})
	}

	got := text(shown(t, 80, 24, on("ng-1", "northgain/cli"), on("api-1", "northgain/api"), on("ng-2", "Northgain/cli")))

	want := `│ northgain/api +1 │\n│ ▸  ● api-1 +│\n│ northgain/cli +2 │\n│    ● ng-1 +│\n│    ● ng-2 +│\n`
	if !regexp.MustCompile(want).MatchString(got) {
		t.Errorf("the screen does not match %s:\n%s", want, got)
	}
}

func TestDraw_SaysWhatTheUserNeedsToKnow(t *testing.T) {
	problem := &ng.Diagnostic{Summary: "Docker does not answer", Detail: "cannot connect", Fix: "open -a Docker"}
	question := listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea or coffee?"})
	failure := listed("bravo", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnError, Message: "Usage limit reached."})
	stopped := listed("charlie", "worker", ng.Repo{}, ng.Activity{State: ng.AgentStopped})
	paused := listed("echo", "worker", ng.Repo{}, ng.Activity{State: "paused"})
	unread := listed("delta", "worker", ng.Repo{}, ng.Activity{State: ng.AgentRunning})
	unread.Unread = &ng.Diagnostic{Summary: "ng could not read what worker delta is doing", Detail: "docker is busy"}
	many := manyWorking(20)
	many = append(many, listed("zulu", "worker", many[0].Repos[0], question.Activity))
	tests := []struct {
		name          string
		width, height int
		msg           tea.Msg
		want          []string
	}{
		{name: "a window too narrow", width: 79, height: 24, want: []string{"at least 80x24", "79x24 now"}},
		{name: "a window too low", width: 80, height: 23, want: []string{"at least 80x24", "80x23 now"}},
		{name: "before the first list", width: 80, height: 24, want: []string{"Looking for agents"}},
		{name: "no agents", width: 80, height: 24, msg: agentsMsg{}, want: []string{"ng start worker <ticket>"}},
		{name: "no agents, with room for more", width: 140, height: 42, msg: agentsMsg{}, want: []string{"No agents yet.", "ng start worker <name>"}},
		{name: "no agents, in the narrowest window with a session", width: 110, height: 24, msg: agentsMsg{}, want: []string{"each in its own Docker", "container.", "Select one and it shows here."}},
		{name: "Docker down", width: 80, height: 24, msg: agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: problem}},
			want: []string{"docker ✗", "Docker does not answer", "cannot connect", "open -a Docker", "comes back by itself"}},
		{name: "Docker down, with room for more", width: 140, height: 42, msg: agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: problem}},
			want: []string{"docker ✗", "cannot connect", "open -a Docker"}},
		{name: "a question", width: 140, height: 42, msg: list(question, failure),
			want: []string{"alpha cannot continue until you answer:", "Tea or coffee?", "Press enter to answer in its live session.", "ctrl-] brings you back.", "enter answer", "1 agent stopped on an error: bravo"}},
		{name: "an error", width: 140, height: 42, msg: list(failure, question),
			want: []string{"bravo stopped on an error:", "Usage limit reached.", "Press enter to open its live session.", "enter attach", "1 agent has a question for you: alpha"}},
		{name: "a question out of view", width: 80, height: 24, msg: list(many...), want: []string{"?  1 blocked", "more"}},
		{name: "a stopped agent", width: 140, height: 42, msg: list(stopped), want: []string{"■ stopped", "Press enter to start it again.", "enter start"}},
		{name: "a status ng could not read", width: 140, height: 42, msg: list(unread), want: []string{"◇ running", "could not read what worker delta is doing: docker is busy"}},
		{name: "a status ng could not read, in a small window", width: 80, height: 24, msg: list(unread), want: []string{"status not read: docker is busy"}},
		{name: "a paused agent", width: 80, height: 24, msg: list(paused), want: []string{"its container is paused"}},
		{name: "a paused agent, with room for more", width: 140, height: 42, msg: list(paused), want: []string{"cannot be attached to from where its container stands"}},
		{name: "a problem with no fix", width: 80, height: 24, msg: agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: &ng.Diagnostic{Summary: "ng could not list the agents"}}},
			want: []string{"ng could not list the agents", "comes back by itself"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := sized(t, tt.width, tt.height)
			if tt.msg != nil {
				m, _ = update(t, m, tt.msg)
			}
			m = press(t, m, "j")

			got := text(m)

			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("the screen does not say %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestDraw_FillsTheWindowExactlyWhateverAnAgentSays(t *testing.T) {
	odd := someAgents(t)
	for i, message := range []string{strings.Repeat("日本語 ", 400), strings.Repeat("x", 2048), "👩‍👩‍👧 é", "a\u200bb"} {
		odd = append(odd, listed(fmt.Sprintf("odd-%d", i), "a-kind-with-a-name-of-31-letters", ng.Repo{},
			ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: message}))
	}
	for _, size := range [][2]int{{80, 24}, {109, 24}, {110, 24}, {200, 60}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			m := shown(t, size[0], size[1], odd...)
			for range m.rows {
				m, _ = update(t, m, lastLinesMsg{read: m.asked, lines: []string{strings.Repeat("─", 400), "日本語"}})
				for _, help := range []bool{false, true} {
					m.help = help
					lines := strings.Split(m.draw(), "\n")
					if len(lines) != size[1] {
						t.Errorf("on %s, help %t: %d lines", m.selected, help, len(lines))
					}
					for i, line := range lines {
						// Lip Gloss leaves out, under the help, the blanks at the end of a line.
						if got := lipgloss.Width(line); got > size[0] || !help && got != size[0] {
							t.Errorf("on %s, help %t: line %d is %d cells", m.selected, help, i, got)
						}
					}
				}
				m.help = false
				if !strings.Contains(text(m), "▸") {
					t.Errorf("%s is selected and not in view", m.selected)
				}
				m = press(t, m, "j")
			}
		})
	}
}

func TestDraw_TheHelpIsCentredOverTheScreen(t *testing.T) {
	m := press(t, shown(t, 80, 24, someAgents(t)...), "?")

	lines := strings.Split(text(m), "\n")

	want := map[int]string{
		0:  "  ng ╭ Help ──────────────────────────────────────────────────────────────╮un ○",
		1:  "╭ [0]│  ↑ ↓ / j k   Move the selection                                    │────╮",
		15: "│    │  ●  working   It is at work                                        │    │",
		23: " ↑↓/j╰────────────────────────────────────────────────────────────────────╯",
	}
	for i, line := range want {
		if len(lines) <= i || lines[i] != line {
			t.Errorf("line %d is not %q:\n%s", i, line, strings.Join(lines, "\n"))
		}
	}
}

func TestHubLight_IsGreenRedYellowOrGreyEachWithItsOwnSymbol(t *testing.T) {
	theme := newTheme(nil, everyColour)
	tests := []struct {
		name    string
		seen    bool
		problem *ng.Diagnostic
		hub     ng.HubState
		want    span
	}{
		{name: "before Docker answers", hub: ng.HubAnswering, want: theme.second("○")},
		{name: "Docker not running", seen: true, problem: &ng.Diagnostic{Reason: ng.ReasonNotRunning}, hub: ng.HubAnswering, want: theme.second("○")},
		{name: "answering", seen: true, hub: ng.HubAnswering, want: span{text: "●", color: theme.green}},
		{name: "answering while a list failed", seen: true, problem: &ng.Diagnostic{Reason: ng.ReasonListFailed}, hub: ng.HubAnswering, want: span{text: "●", color: theme.green}},
		{name: "not answering", seen: true, hub: ng.HubNotAnswering, want: span{text: "✗", color: theme.rose}},
		{name: "in a state ng does not change", seen: true, hub: ng.HubUnusable, want: span{text: "✗", color: theme.rose}},
		{name: "not looked at", seen: true, hub: ng.HubUnknown, want: theme.second("○")},
		{name: "missing", seen: true, hub: ng.HubMissing, want: span{text: "○", color: theme.yellow}},
		{name: "stopped", seen: true, hub: ng.HubStopped, want: span{text: "○", color: theme.yellow}},
		{name: "starting", seen: true, hub: ng.HubStarting, want: span{text: "○", color: theme.yellow}},
		{name: "restarting", seen: true, hub: ng.HubRestarting, want: span{text: "○", color: theme.yellow}},
		{name: "another ng's version", seen: true, hub: ng.HubOtherVersion, want: span{text: "○", color: theme.yellow}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := model{theme: theme, seen: tt.seen, problem: tt.problem, waking: ng.WakingReport{Hub: tt.hub}}

			if got := m.hubLight(); got != tt.want {
				t.Errorf("hubLight() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDraw_TheTopBarBlamesDockerOnlyWhenItDoesNotAnswer(t *testing.T) {
	for reason, want := range map[ng.Reason]string{ng.ReasonNotRunning: "docker ✗", ng.ReasonCheckFailed: "docker ✗", ng.ReasonListFailed: "docker ●"} {
		m, _ := update(t, sized(t, 80, 24), agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: &ng.Diagnostic{Reason: reason}}})

		if got := text(m); !strings.Contains(got, want) {
			t.Errorf("%s does not show %q:\n%s", reason, want, got)
		}
	}
}

func TestDraw_EachStatusHasItsOwnSymbolAndNoneIsOrange(t *testing.T) {
	theme := newTheme(nil, everyColour)
	seen := map[string]ng.AgentState{}
	for _, state := range []ng.AgentState{ng.AgentRunning, ng.AgentWorking, ng.AgentBlocked, ng.AgentWaiting, ng.AgentDone, ng.AgentStopped, ng.AgentFailed, "paused"} {
		looks := theme.badge(state)
		if other, taken := seen[looks.text]; taken {
			t.Errorf("%s and %s both show %q", state, other, looks.text)
		}
		seen[looks.text] = state
		if looks.color == theme.orange || looks.fill == theme.orange {
			t.Errorf("%s is orange", state)
		}
	}
}

func TestUpdate_ARowDoesNotMoveBecauseAStatusChanged(t *testing.T) {
	agents := someAgents(t)
	m := shown(t, 80, 24, agents...)
	before := targets(m)
	for i := range agents {
		agents[i].Activity = ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion}
	}

	m, _ = update(t, m, list(agents...))

	if got := targets(m); !slices.Equal(got, before) {
		t.Errorf("rows are %v, want %v", got, before)
	}
}

func TestPress_MovesTheSelection(t *testing.T) {
	tests := []struct {
		name string
		keys string
		want string
	}{
		{name: "the first agent is selected", want: "ng-125"},
		{name: "down", keys: "j", want: "ng-135"},
		{name: "up past the first stays", keys: "k", want: "ng-125"},
		{name: "down goes on into the other panel", keys: "jjjj", want: "standards"},
		{name: "down past the last stays", keys: "jjjjjjjj", want: "ui-ideas"},
		{name: "a panel's number goes to its first agent", keys: "2", want: "standards"},
		{name: "a panel's number goes back to the agent it had", keys: "jj2j1", want: "ng-94"},
		{name: "the number of the panel it is in stays", keys: "j1", want: "ng-135"},
		{name: "nothing moves under the help", keys: "?j", want: "ng-125"},
		{name: "the help closes", keys: "??j", want: "ng-135"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, shown(t, 80, 24, someAgents(t)...), tt.keys)

			if m.selected != tt.want {
				t.Errorf("%s is selected, want %s", m.selected, tt.want)
			}
		})
	}
}

func TestUpdate_TheSelectionStaysOnItsAgent(t *testing.T) {
	agents := someAgents(t)
	without := func(target string) []ng.ListedAgent {
		return slices.DeleteFunc(slices.Clone(agents), func(a ng.ListedAgent) bool { return a.Target == target })
	}
	down := agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: &ng.Diagnostic{}}}
	tests := []struct {
		name     string
		starting bool
		msgs     []tea.Msg
		want     string
	}{
		{name: "one above it is removed", msgs: []tea.Msg{list(without("ng-125")...)}, want: "ng-135"},
		{name: "it is removed, so the next takes its place", msgs: []tea.Msg{list(without("ng-135")...)}, want: "ng-94"},
		{name: "Docker goes and comes back", msgs: []tea.Msg{down, list(agents...)}, want: "ng-135"},
		{name: "Docker goes and comes back while the screen starts an agent", starting: true, msgs: []tea.Msg{down, list(agents...)}, want: "ng-135"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, shown(t, 80, 24, agents...), "j")
			if tt.starting {
				m = m.withStart(start{agent: ng.Agent{Kind: "worker", Target: "zulu"}, step: "Starting…"}).arrange()
			}

			for _, msg := range tt.msgs {
				m, _ = update(t, m, msg)
			}

			if m.selected != tt.want {
				t.Errorf("%s is selected, want %s", m.selected, tt.want)
			}
		})
	}
}

func TestUpdate_ReadsTheSessionOfOnlyABlockedAgentAndDropsOneTheUserLeft(t *testing.T) {
	m := shown(t, 140, 42, someAgents(t)...)
	m, finished := update(t, m, key("j"))
	m, blocked := update(t, m, key("j"))
	if finished != nil || blocked == nil {
		t.Fatalf("reads the session of a finished agent: %t, of a blocked one: %t; want only the blocked one", finished != nil, blocked != nil)
	}
	read := blocked()

	here, _ := update(t, m, read)
	if got := text(here); !strings.Contains(got, "the end of ng-94") {
		t.Errorf("the blocked agent's last lines are not shown:\n%s", got)
	}
	left, _ := update(t, press(t, m, "k"), read)
	if got := text(left); strings.Contains(got, "the end of ng-94") {
		t.Errorf("another agent's last lines are shown:\n%s", got)
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 141, Height: 42}} {
		if _, cmd := update(t, here, size); cmd != nil {
			t.Errorf("reads the session again when the window becomes %dx%d", size.Width, size.Height)
		}
	}
}

func TestUpdate_ReadsABlockedAgentsSessionOnceMoreThenStops(t *testing.T) {
	asks := list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked}))
	m, first := chooseFirst(t, sized(t, 140, 42), asks)

	m, later := update(t, m, first())
	m, second := update(t, m, readAgainMsg{change: m.changes})
	if later == nil || second == nil {
		t.Fatalf("a second read is due: %t, and starts: %t; want both", later != nil, second != nil)
	}
	m, more := update(t, m, second())

	if more != nil {
		t.Error("something follows the second read, though nothing changed")
	}
	if _, stale := update(t, m, readAgainMsg{change: m.changes - 1}); stale != nil {
		t.Error("a timer of an earlier change starts a read")
	}
	if _, next := update(t, m, asks); next == nil {
		t.Error("a new list does not read the session")
	}
}

func TestUpdate_AChangeIsFollowedByAReadThatStartsLater(t *testing.T) {
	asks := list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked}))
	for _, tt := range []struct {
		name string
		// slow says the change comes while the first read has yet to answer.
		slow bool
	}{
		{name: "after the first read answered"},
		{name: "while the first read runs", slow: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, read := chooseFirst(t, sized(t, 140, 42), asks)
			if !tt.slow {
				m, _ = update(t, m, read())
			}
			m, changed := update(t, m, asks)
			if !tt.slow {
				read = changed
			}

			m, timer := update(t, m, read())
			_, later := update(t, m, readAgainMsg{change: m.changes})

			if timer == nil || later == nil {
				t.Errorf("a later read is due: %t, and starts: %t; want both", timer != nil, later != nil)
			}
		})
	}
}

func TestDraw_SaysWhenItRefreshedOnlyOnceDockerAnswered(t *testing.T) {
	down, _ := update(t, sized(t, 140, 42), agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: &ng.Diagnostic{Summary: "Docker is not running"}}})

	if got := text(down); strings.Contains(got, "refreshed") {
		t.Errorf("says when it refreshed, though Docker never answered:\n%s", got)
	}
	if got := text(shown(t, 140, 42)); !strings.Contains(got, "refreshed") {
		t.Errorf("does not say when it refreshed:\n%s", got)
	}
}

func TestDraw_SaysOnlyANewerReleaseIsOutNamingNgUpdate(t *testing.T) {
	newest, _ := ng.ParseVersion("v0.3.0")
	for _, tt := range []struct {
		name  string
		check checkedMsg
		want  bool
	}{
		{name: "newer", check: checkedMsg{CheckUpdateResult: setup.CheckUpdateResult{Newest: newest, Newer: true}}, want: true},
		{name: "not newer", check: checkedMsg{CheckUpdateResult: setup.CheckUpdateResult{Newest: newest}}},
		{name: "a failed check", check: checkedMsg{err: errors.New("no network")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := update(t, shown(t, 140, 42), tt.check)

			if got := text(m); strings.Contains(got, "↑ v0.3.0 is out: ng update") != tt.want {
				t.Errorf("says a newer ng is out: %t, want %t:\n%s", !tt.want, tt.want, got)
			}
		})
	}
}

func TestDraw_ACrowdedBarLeavesOutTheRefreshTimeThenANewerRelease(t *testing.T) {
	// The longest target ng takes, and a long version a release can reach.
	longTarget := "a-worker-whose-name-is-the-most"
	for _, tt := range []struct {
		name              string
		build             func(t *testing.T) model
		newest            string
		words             string
		notice, refreshed bool
	}{
		{name: "room for both", build: func(t *testing.T) model { t.Helper(); return shown(t, 140, 42, someAgents(t)...) }, newest: "v0.3.0", words: "q quit", notice: true, refreshed: true},
		{name: "room for the release alone", build: func(t *testing.T) model { t.Helper(); return shown(t, leastBeside, 42, someAgents(t)...) }, newest: "v0.3.0", words: "q quit", notice: true},
		{name: "room for neither, attached", newest: "v10.200.3000", build: func(t *testing.T) model {
			t.Helper()
			m := onSession(t, shown(t, leastBeside, 42, someAgents(t)...), "marmalade")
			m.live.agent.Target = longTarget
			return m
		}, words: "Keys go to " + longTarget + ".", refreshed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			newest, _ := ng.ParseVersion(tt.newest)
			m, _ := update(t, tt.build(t), checkedMsg{CheckUpdateResult: setup.CheckUpdateResult{Newest: newest, Newer: true}})

			bar := text(m)[strings.LastIndex(text(m), "\n")+1:]
			if !strings.Contains(bar, tt.words) {
				t.Errorf("the bottom bar cuts %q:\n%s", tt.words, bar)
			}
			if got := strings.Contains(bar, "↑ "+tt.newest+" is out:"); got != tt.notice {
				t.Errorf("says a newer ng is out: %t, want %t:\n%s", got, tt.notice, bar)
			}
			if got := strings.Contains(bar, "refreshed"); got != tt.refreshed {
				t.Errorf("says when it refreshed: %t, want %t:\n%s", got, tt.refreshed, bar)
			}
		})
	}
}

func TestDraw_TheSmallestWindowLeavesOutANewerRelease(t *testing.T) {
	newest, _ := ng.ParseVersion("v0.3.0")

	m, _ := update(t, shown(t, 80, 24), checkedMsg{CheckUpdateResult: setup.CheckUpdateResult{Newest: newest, Newer: true}})

	if got := text(m); strings.Contains(got, "is out") {
		t.Errorf("says a newer ng is out in a window too narrow for it:\n%s", got)
	}
}

func TestDraw_AQuestionStaysUnderItsRowWhenAReadFailed(t *testing.T) {
	asks := listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: strings.Repeat("Tea? ", 200)})
	asks.Unread = &ng.Diagnostic{Summary: "ng could not read what worker alpha is doing", Detail: "docker is busy"}

	for _, width := range []int{80, 110} {
		got := text(shown(t, width, 24, asks))

		for _, want := range []string{"?  1 blocked", "Tea? Tea?", "status not read"} {
			if !strings.Contains(got, want) {
				t.Errorf("the screen does not say %q:\n%s", want, got)
			}
		}
	}
}

func TestUpdate_ReadsASessionOnlyOnceAtATime(t *testing.T) {
	agents := []ng.ListedAgent{listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked})}
	m, first := chooseFirst(t, sized(t, 140, 42), list(agents...))

	m, second := update(t, m, list(agents...))
	m, _ = update(t, m, first())
	_, third := update(t, m, list(agents...))

	if second != nil || third == nil {
		t.Errorf("reads again before the first answered: %t, and after: %t; want only after", second != nil, third != nil)
	}
}

func TestUpdate_AnAnsweredQuestionsLastLinesAreNotShownUnderTheNext(t *testing.T) {
	doing := func(state ng.AgentState) agentsMsg {
		return list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: state, Message: "Input needs response"}))
	}
	m, first := chooseFirst(t, sized(t, 140, 42), doing(ng.AgentBlocked))
	late, _ := update(t, m, doing(ng.AgentWorking))
	late, _ = update(t, late, doing(ng.AgentBlocked))
	held, _ := update(t, m, first())
	held, _ = update(t, held, doing(ng.AgentWorking))
	held, _ = update(t, held, doing(ng.AgentBlocked))

	late, _ = update(t, late, first())

	for name, m := range map[string]model{"read before the answer": held, "read after it": late} {
		if got := text(m); strings.Contains(got, "the end of alpha") {
			t.Errorf("the first question's lines, %s, are under the second, in the same words:\n%s", name, got)
		}
	}
}

func TestUpdate_AnAgentMadeAgainDoesNotShowTheOldOnesLastLines(t *testing.T) {
	old := listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnError, Message: "Usage limit reached."})
	again := old
	again.Created = old.Created.Add(time.Hour)
	m, first := chooseFirst(t, sized(t, 140, 42), list(old))
	m, _ = update(t, m, first())

	m, _ = update(t, m, list(again))

	if got := text(m); strings.Contains(got, "the end of alpha") {
		t.Errorf("the removed agent's last lines are shown:\n%s", got)
	}
}

func TestUpdate_AFailedReadKeepsTheLinesOfTheSameQuestion(t *testing.T) {
	asks := list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked}))
	m, first := chooseFirst(t, sized(t, 140, 42), asks)
	m, _ = update(t, m, first())
	m, _ = update(t, m, asks)

	m, _ = update(t, m, lastLinesMsg{read: m.asked})

	if got := text(m); !strings.Contains(got, "the end of alpha") {
		t.Errorf("the lines are gone:\n%s", got)
	}
}

func TestDraw_BlockedAgentsNamesWrapWholeInTheNarrowestPanel(t *testing.T) {
	var agents []ng.ListedAgent
	for i := range 12 {
		agents = append(agents, listed(fmt.Sprintf("ng-%d", 120+i), "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion}))
	}

	m := shown(t, 110, 24, agents...)

	got := strings.Join(m.session(110-leastListsWidth, 22), "\n")
	for _, a := range agents {
		if !strings.Contains(got, a.Target) {
			t.Errorf("%s is not named whole:\n%s", a.Target, got)
		}
	}
}

func TestDraw_AFailedListKeepsTheAgentsAndSaysSo(t *testing.T) {
	m := press(t, shown(t, 80, 24, someAgents(t)...), "j")
	failed := agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: someAgents(t), Problem: &ng.Diagnostic{Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: "too slow"}}}

	m, _ = update(t, m, failed)

	for _, want := range []string{"▸  ✓ ng-135", "ng could not list the agents: too slow", "docker ●"} {
		if got := text(m); !strings.Contains(got, want) {
			t.Errorf("the screen does not say %q:\n%s", want, got)
		}
	}
}

func TestDraw_ALongKindLeavesRoomForTheNameAndStatus(t *testing.T) {
	m := shown(t, 110, 24, listed("my-long-agent", "a-kind-with-a-name-of-31-letters", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))

	if got := strings.Join(m.lists(), "\n"); !strings.Contains(got, "my-long-agent") || !strings.Contains(got, "●") {
		t.Errorf("the row has lost its name or status:\n%s", got)
	}
}

func TestUpdate_TheNoteGoesOnceItsAgentChanged(t *testing.T) {
	as := func(state ng.AgentState) agentsMsg {
		return list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: state}))
	}
	m, _ := chooseFirst(t, sized(t, 80, 24), as("paused"))
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	same, _ := update(t, m, as("paused"))
	resumed, _ := update(t, m, as(ng.AgentWorking))

	if got := same.bottomBar(); !strings.Contains(got, "its container is paused") {
		t.Errorf("the note went with nothing changed: %s", got)
	}
	if got := resumed.bottomBar(); strings.Contains(got, "its container is paused") {
		t.Errorf("the note still says the agent is paused: %s", got)
	}
}

func TestDraw_WhatToDoIsNeverCutOffByWhatTheAgentSays(t *testing.T) {
	for _, message := range []string{"Tea?", strings.Repeat("a long question ", 120)} {
		blocked := func(target string) ng.ListedAgent {
			return listed(target, "worker", ng.Repo{}, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: message})
		}
		m := shown(t, 110, 24, blocked("alpha"), blocked("bravo"))
		m, _ = update(t, m, lastLinesMsg{read: m.asked, lines: slices.Repeat([]string{"a line"}, mostLastLines)})

		for _, want := range []string{"Press enter to answer", "has a question for you: bravo"} {
			if got := text(m); !strings.Contains(got, want) {
				t.Errorf("a question of %d letters leaves out %q:\n%s", len(message), want, got)
			}
		}
	}
}

func TestPress_QAndCtrlCEndTheScreen(t *testing.T) {
	m := shown(t, 80, 24, someAgents(t)...)
	for _, tt := range []struct {
		key  tea.KeyPressMsg
		want tea.Msg
	}{{key("q"), tea.Quit()}, {tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, tea.Interrupt()}} {
		if _, cmd := update(t, m, tt.key); cmd == nil || cmd() != tt.want {
			t.Errorf("%s does not end the screen with %T", tt.key, tt.want)
		}
	}

}

func TestPress_EnterSaysWhyAPausedAgentCannotBeAttachedInTheSmallestWindow(t *testing.T) {
	m := shown(t, 80, 24, listed(strings.Repeat("a", 40), "worker", ng.Repo{}, ng.Activity{State: "paused"}))

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if got := m.bottomBar(); !strings.Contains(got, "its container is paused") {
		t.Errorf("enter on a paused agent says %q, want why it cannot be attached to", got)
	}
}

func TestDraw_ANoteDoesNotHideThatTheListFailed(t *testing.T) {
	alpha := listed("alpha", "worker", ng.Repo{}, ng.Activity{State: "paused"})
	m, _ := update(t, shown(t, 80, 24, alpha), tea.KeyPressMsg{Code: tea.KeyEnter})
	failed := list(alpha)
	failed.Problem = &ng.Diagnostic{Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: "docker is busy"}

	m, _ = update(t, m, failed)

	if got := m.bottomBar(); !strings.Contains(got, "ng could not list the agents") {
		t.Errorf("the bottom bar says %q, want that the list failed", got)
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = update(t, m, failed)
	if got := m.bottomBar(); !strings.Contains(got, "its container is paused") {
		t.Errorf("the bottom bar says %q once the list failed again, want what enter just said", got)
	}
}

func TestDraw_ALongRepoNameLeavesTheStatusWhole(t *testing.T) {
	long := ng.Repo{Name: "github.com/northgain-engineering/customer-notifications-service"}

	got := text(shown(t, 110, 24, listed("alpha", "researcher", long, ng.Activity{State: ng.AgentWorking})))

	if !strings.Contains(got, "… · ● working") {
		t.Errorf("the status is cut off:\n%s", got)
	}
}

func TestDraw_TheSessionPanelSaysTheWholeReasonTheListFailed(t *testing.T) {
	failed := list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))
	failed.Problem = &ng.Diagnostic{Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: strings.Repeat("docker is busy ", 10) + "until noon"}

	m, _ := chooseFirst(t, sized(t, 110, 24), failed)

	if got := text(m); !strings.Contains(got, "until noon") {
		t.Errorf("the reason is cut off:\n%s", got)
	}
}

func TestDraw_AQuestionKeepsItsRoomInTheSessionPanel(t *testing.T) {
	asks := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: strings.Repeat("Tea? ", 20) + "Coffee?"}
	stopped := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnError}
	var others []ng.ListedAgent
	for i := range 12 {
		others = append(others, listed(fmt.Sprintf("asks-%d", i), "worker", ng.Repo{}, asks), listed(fmt.Sprintf("stopped-%d", i), "worker", ng.Repo{}, stopped))
	}
	for _, tt := range []struct {
		name   string
		others []ng.ListedAgent
		want   []string
	}{
		{name: "beside a long reason the list failed", want: []string{"Coffee?", "docker is busy", "…"}},
		{name: "beside many blocked agents too", others: others, want: []string{"Tea? Tea?", "to answer in its live session."}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			failed := list(append([]ng.ListedAgent{listed("alpha", "worker", ng.Repo{}, asks)}, tt.others...)...)
			failed.Problem = &ng.Diagnostic{Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: strings.Repeat("docker is busy ", 60)}
			m, _ := chooseFirst(t, sized(t, 110, 24), failed)

			got := strings.Join(m.session(110-leastListsWidth, 22), "\n")

			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("the panel does not say %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestDraw_ALongQuestionIsMarkedWhereItIsCut(t *testing.T) {
	long := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: strings.Repeat("word ", 400)}

	m := shown(t, 80, 24, listed("alpha", "worker", ng.Repo{Name: "github.com/northgain/cli"}, long))

	if got := text(m); !strings.Contains(got, "│       …") {
		t.Errorf("nothing says the question goes on:\n%s", got)
	}
}

// someAgents is one agent of each kind of row, in the order List gives them.
func someAgents(t *testing.T) []ng.ListedAgent {
	t.Helper()
	repo := func(address string) ng.Repo {
		parsed, err := ng.ParseRepo(address)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	cli, monorepo := repo("https://github.com/northgain/cli"), repo("https://github.com/northgain/monorepo")
	question := "Should I drop support for 256-colour terminals?"
	return []ng.ListedAgent{
		listed("standards", "griller", ng.Repo{}, ng.Activity{State: ng.AgentWaiting}),
		listed("ui-ideas", "researcher", ng.Repo{}, ng.Activity{State: ng.AgentStopped}),
		listed("api-42", "worker", monorepo, ng.Activity{State: ng.AgentFailed}),
		listed("ng-125", "worker", cli, ng.Activity{State: ng.AgentWorking}),
		listed("ng-135", "worker", cli, ng.Activity{State: ng.AgentDone}),
		listed("ng-94", "worker", cli, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: question}),
	}
}

func manyWorking(count int) []ng.ListedAgent {
	var agents []ng.ListedAgent
	for i := range count {
		agents = append(agents, listed(fmt.Sprintf("agent-%02d", i), "worker", ng.Repo{Name: "github.com/northgain/cli"}, ng.Activity{State: ng.AgentWorking}))
	}
	return agents
}

func TestDraw_WorkersWithSeveralReposAndNoMainOneAreBetweenTheReposAndNoRepo(t *testing.T) {
	cli, web := ng.Repo{Name: "github.com/northgain/cli"}, ng.Repo{Name: "github.com/northgain/web"}
	several := listed("several", "worker", cli, ng.Activity{State: ng.AgentWorking})
	several.Repos = append(several.Repos, web)
	onTicket := several
	onTicket.Target, onTicket.OnTicket = "ng-7", true

	got := text(shown(t, 140, 42, listed("bare", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), several, onTicket))

	want := regexp.MustCompile(`│ northgain/cli +1 │[^●]*● ng-7 [^●]*│ Several repos +1 │[^●]*● several [^●]*│ No repo +1 │[^●]*● bare `)
	if !want.MatchString(got) {
		t.Errorf("the workers are not grouped in order, want %s:\n%s", want, got)
	}
	if !strings.Contains(got, "worker · northgain/cli, northgain/web · ● working") {
		t.Errorf("the selected agent's panel does not name both its repos:\n%s", got)
	}
}

func listed(target, kind string, repo ng.Repo, doing ng.Activity) ng.ListedAgent {
	a := ng.Agent{Target: target, Kind: kind, Harness: "fake"}
	if repo != (ng.Repo{}) {
		a.Repos = []ng.Repo{repo}
	}
	return ng.ListedAgent{Agent: a, Activity: doing}
}

func list(agents ...ng.ListedAgent) agentsMsg {
	return agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: agents}, at: time.Date(2026, 12, 24, 10, 18, 4, 0, time.UTC)}
}

func sized(t *testing.T, width, height int) model {
	t.Helper()
	m, _ := update(t, newModel(wiring{readSession: func(read int, of ng.Agent) tea.Cmd {
		return func() tea.Msg {
			return lastLinesMsg{read: read, lines: []string{"the end of " + of.Target}}
		}
	}, openSession: func(of ng.Agent, _ image.Point) (*liveSession, error) {
		return nil, errors.New("no session opens for " + of.Target + " in this test")
	}, saveSizes: func(ng.ScreenLayout) tea.Cmd { return nil }}), tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

// chooseFirst lists agents then presses j, since the screen selects nothing until the user picks a row.
func chooseFirst(t *testing.T, m model, agents agentsMsg) (model, tea.Cmd) {
	t.Helper()
	m, _ = update(t, m, agents)
	return update(t, m, key("j"))
}

func shown(t *testing.T, width, height int, agents ...ng.ListedAgent) model {
	t.Helper()
	m, _ := chooseFirst(t, sized(t, width, height), list(agents...))
	return m
}

func update(t *testing.T, m model, msg tea.Msg) (model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	after, ok := next.(model)
	if !ok {
		t.Fatalf("Update returned a %T", next)
	}
	return after, cmd
}

func key(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: []rune(text)[0], Text: text}
}

func press(t *testing.T, m model, keys string) model {
	t.Helper()
	for _, k := range keys {
		m, _ = update(t, m, key(string(k)))
	}
	return m
}

func targets(m model) []string {
	var names []string
	for _, a := range m.rows {
		names = append(names, a.Target)
	}
	return names
}

// text is the screen without its colours and the blanks at the ends of its lines.
func text(m model) string {
	plain := regexp.MustCompile(`\x1b\[[0-9;:]*m`).ReplaceAllString(m.draw(), "")
	lines := strings.Split(plain, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func TestDraw_AnAgentOnATicketShowsItsTitleAboveItsTicketWhateverItsState(t *testing.T) {
	m := shown(t, 80, 24, withTitles(t)...)

	want := strings.TrimPrefix(`
 northgain/cli                                                              3
 ▸  ● one fetch at a time for each repo's mirror
      ng-125
    ✓ ng-135
    ?  show an attached harness in full colour
       ng-94
       Should I drop support for 256-colour terminals?
 northgain/monorepo                                                         1
    ✗ fix login on safari
      api-42
`, "\n")
	if got := insidePanels(text(m)); !strings.Contains(got, want) {
		t.Errorf("the lists are\n%s\nwant in them\n%s", got, want)
	}
}

func TestDraw_ATitleTooLongForItsRowIsCutAndItsTicketShowsWhole(t *testing.T) {

	got := insidePanels(text(shown(t, 80, 24, longTitled())))

	if !strings.Contains(got, " ▸  ● word word") || !strings.Contains(got, "…\n      ng-125\n") {
		t.Errorf("the long title is not cut above its ticket:\n%s", got)
	}
}

// ng-135 has no title, as an agent made before agents kept one.
func withTitles(t *testing.T) []ng.ListedAgent {
	t.Helper()
	titles := map[string]string{
		"ng-125": "one fetch at a time for each repo's mirror",
		"ng-94":  "show an attached harness in full colour",
		"api-42": "fix login on safari",
	}
	agents := someAgents(t)
	for i, a := range agents {
		if a.Kind == ng.WorkerKind {
			agents[i].OnTicket, agents[i].TicketTitle = true, titles[a.Target]
		}
	}
	return agents
}

func insidePanels(screen string) string {
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(strings.Trim(line, "│"), " ")
	}
	return strings.Join(lines, "\n")
}

func longTitled() ng.ListedAgent {
	long := listed("ng-125", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})
	long.OnTicket, long.TicketTitle = true, strings.Repeat("word ", 20)[:99]
	return long
}

func TestPress_EachPanelsKeyGoesToItAndBackToTheRowItHeld(t *testing.T) {
	m := shown(t, 140, 42, inEachPanel(2)...)
	// Each step goes on from where the one before left the screen.
	for _, step := range []struct{ name, keys, want string }{
		{name: "1 goes to the first worker", keys: "1", want: "worker-00"},
		{name: "a row lower in Workers", keys: "j", want: "worker-01"},
		{name: "0 goes back to the orchestrator selected first", keys: "0", want: "orchestrator-00"},
		{name: "a row lower in Orchestrators", keys: "j", want: "orchestrator-01"},
		{name: "2 goes to the first other agent", keys: "2", want: "other-00"},
		{name: "1 goes back to the worker it held", keys: "1", want: "worker-01"},
		{name: "0 goes back to the orchestrator it held", keys: "0", want: "orchestrator-01"},
	} {
		m = press(t, m, step.keys)

		if at, _ := m.current(); at.Target != step.want {
			t.Fatalf("%s: %s is selected, want %s", step.name, at.Target, step.want)
		}
	}
}

func TestDraw_TheSmallestWindowShowsEachPanelsSelectedRow(t *testing.T) {
	m := shown(t, 80, 24, inEachPanel(10)...)
	for _, p := range []pane{orchestratorsPane, workersPane, othersPane} {
		rows, from := m.inPane(p)
		m, _ = m.choose(from + len(rows) - 1)

		want := regexp.MustCompile(`\[` + fmt.Sprint(int(p)) + `\] ` + p.name() + ` \(10\)[^╰]*▸  ● ` + rows[len(rows)-1].Target + ` `)
		if got := text(m); !want.MatchString(got) {
			t.Errorf("the selected row of %s is not in view, want %s:\n%s", p.name(), want, got)
		}
	}
}

func inEachPanel(count int) []ng.ListedAgent {
	var agents []ng.ListedAgent
	for _, kind := range []string{ng.OrchestratorKind, ng.WorkerKind, "other"} {
		for i := range count {
			agents = append(agents, listed(fmt.Sprintf("%s-%02d", kind, i), kind, ng.Repo{}, ng.Activity{State: ng.AgentWorking}))
		}
	}
	return agents
}

func TestUpdate_NothingIsSelectedWhenTheScreenOpens(t *testing.T) {
	m, _ := update(t, sized(t, 140, 42), list(inEachPanel(1)...))

	if at, found := m.current(); found || strings.Contains(text(m), "▸") {
		t.Errorf("%s is selected, want nothing until the user picks a row:\n%s", at.Target, text(m))
	}
	for _, want := range []string{"Select an agent and it shows here.", "↑↓/jk select"} {
		if !strings.Contains(text(m), want) {
			t.Errorf("the screen does not say %q:\n%s", want, text(m))
		}
	}
}

func TestUpdate_BeforeTheUserPicksNoKeyOrClickActsOnAnAgent(t *testing.T) {
	for name, msg := range map[string]tea.Msg{
		"enter":                        tea.KeyPressMsg{Code: tea.KeyEnter},
		"S":                            key("S"),
		"X":                            key("X"),
		"a click on the session panel": tea.MouseClickMsg{X: 80, Y: 20, Button: tea.MouseLeft},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := update(t, sized(t, 140, 42), list(inEachPanel(1)...))

			m, cmd := update(t, m, msg)

			if _, found := m.current(); found || cmd != nil || m.live != nil || m.note.text != "" {
				t.Errorf("selected %t, a command %t, attached %t, the note %q; want nothing done", found, cmd != nil, m.live != nil, m.note.text)
			}
		})
	}
}

func TestPress_TheFirstMoveOrPanelKeySelectsTheTopOfTheList(t *testing.T) {
	tests := []struct {
		name   string
		agents []ng.ListedAgent
		key    string
		want   string
	}{
		{name: "j, the first orchestrator", agents: inEachPanel(2), key: "j", want: "orchestrator-00"},
		{name: "k with no orchestrators, the first worker", agents: inEachPanel(1)[1:], key: "k", want: "worker-00"},
		{name: "0, the first orchestrator", agents: inEachPanel(2), key: "0", want: "orchestrator-00"},
		{name: "1, the first worker", agents: inEachPanel(2), key: "1", want: "worker-00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := update(t, sized(t, 140, 42), list(tt.agents...))

			m = press(t, m, tt.key)

			if at, _ := m.current(); at.Target != tt.want {
				t.Errorf("%s is selected, want %s", at.Target, tt.want)
			}
		})
	}
}

func TestDraw_AnEmptyPanelOffersNoKeyToMove(t *testing.T) {
	m := press(t, shown(t, 140, 42, inEachPanel(1)[:2]...), "2")

	if got := text(m); strings.Contains(got, moveKeys) || !strings.Contains(got, "No other agents.") {
		t.Errorf("the empty panel offers %s, or does not say it has none:\n%s", moveKeys, got)
	}
}

func TestUpdate_APanelWhoseAgentsDoNotComeBackToAnEmptiedListKeepsTheFocus(t *testing.T) {
	m := shown(t, 140, 42, inEachPanel(1)[1])
	m, _ = update(t, m, list())

	m, _ = update(t, m, list(inEachPanel(1)[0]))

	if at, found := m.current(); found || m.focus != workersPane {
		t.Errorf("%q is selected, found: %t, and %d has the focus; want nothing, and Workers", at.Target, found, m.focus)
	}
}

func TestUpdate_TheListEmptyingAndComingBackKeepsTheRowOtherAgentsHeld(t *testing.T) {
	all := inEachPanel(2)
	m := press(t, shown(t, 140, 42, all...), "2j")
	m, _ = update(t, m, list())

	m, _ = update(t, m, list(all...))

	if at, found := m.current(); !found || at.Target != "other-01" || m.focus != othersPane {
		t.Errorf("%q is selected, found: %t, and %d has the focus; want other-01, in Other agents", at.Target, found, m.focus)
	}
}

func TestUpdate_TheSelectedAgentNotComingBackLeavesItsPanelTheFocusOnItsNearestRow(t *testing.T) {
	all := inEachPanel(3)
	for _, tt := range []struct {
		name, keys, gone string
		back             []ng.ListedAgent
		want             string
	}{
		{name: "the last of its panel", keys: "1jj", gone: "worker-02", want: "worker-01"},
		{
			name: "after a panel above shrinks", keys: "1", gone: "worker-00",
			back: named(all, "orchestrator-00", "worker-01", "worker-02", "other-00", "other-01", "other-02"), want: "worker-01",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			back := tt.back
			if back == nil {
				back = slices.DeleteFunc(slices.Clone(all), func(a ng.ListedAgent) bool { return a.Target == tt.gone })
			}
			m := press(t, shown(t, 140, 42, all...), tt.keys)
			m, _ = update(t, m, list())

			m, _ = update(t, m, list(back...))

			if at, found := m.current(); !found || at.Target != tt.want {
				t.Errorf("%q is selected, found: %t; want %s, the row nearest %s in its panel", at.Target, found, tt.want, tt.gone)
			}
		})
	}
}

func TestUpdate_TheSelectedAgentComingBackAfterTheOthersIsSelectedAgain(t *testing.T) {
	all := inEachPanel(2)
	for _, tt := range []struct {
		name   string
		before [][]ng.ListedAgent
	}{
		{name: "its neighbour first", before: [][]ng.ListedAgent{named(all, "orchestrator-00", "other-00")}},
		{name: "only another panel's agent first", before: [][]ng.ListedAgent{named(all, "orchestrator-00")}},
		{name: "its neighbour first, then the list empty again", before: [][]ng.ListedAgent{named(all, "orchestrator-00", "other-00"), nil}},
		{name: "its neighbour first, then only another panel's agent", before: [][]ng.ListedAgent{named(all, "orchestrator-00", "other-00"), named(all, "orchestrator-00")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, shown(t, 140, 42, all...), "2j")
			m, _ = update(t, m, list())
			for _, agents := range tt.before {
				m, _ = update(t, m, list(agents...))
			}

			m, _ = update(t, m, list(all...))

			if at, found := m.current(); !found || at.Target != "other-01" {
				t.Errorf("%q is selected, found: %t; want other-01 back", at.Target, found)
			}
		})
	}
}

func TestUpdate_TheSelectedAgentComingBackAfterTheUserActedLeavesTheSelectionWhereTheUserPutIt(t *testing.T) {
	all := inEachPanel(2)
	for _, tt := range []struct {
		name string
		move func(t *testing.T, m model) model
		want string
	}{
		{name: "to another panel", move: func(t *testing.T, m model) model { t.Helper(); return press(t, m, "1") }, want: "worker-00"},
		{name: "not with its own panel's key, which does nothing", move: func(t *testing.T, m model) model { t.Helper(); return press(t, m, "2") }, want: "other-01"},
		{name: "with a click on the row in its place", move: func(t *testing.T, m model) model { t.Helper(); return click(t, m, rowOf(t, m, "other-00")) }, want: "other-00"},
		{name: "attaching to the row in its place", move: func(t *testing.T, m model) model {
			t.Helper()
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
			return m
		}, want: "other-00"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, shown(t, 140, 42, all...), "2j")
			m, _ = update(t, m, list())
			m, _ = update(t, m, list(named(all, "orchestrator-00", "worker-00", "other-00")...))
			m = tt.move(t, m)

			m, _ = update(t, m, list(all...))

			if at, found := m.current(); !found || at.Target != tt.want {
				t.Errorf("%q is selected, found: %t; want %s", at.Target, found, tt.want)
			}
		})
	}
}

// named is the agents of all with these targets.
func named(all []ng.ListedAgent, targets ...string) []ng.ListedAgent {
	return slices.DeleteFunc(slices.Clone(all), func(a ng.ListedAgent) bool { return !slices.Contains(targets, a.Target) })
}

func TestUpdate_NothingSelectedBeforeTheListEmptiesIsNothingSelectedAfter(t *testing.T) {
	m, _ := update(t, sized(t, 140, 42), list(inEachPanel(1)...))
	m, _ = update(t, m, list())

	m, _ = update(t, m, list(inEachPanel(1)...))

	if at, found := m.current(); found || !m.unpicked() {
		t.Errorf("%q is selected, found: %t; want nothing until the user picks a row", at.Target, found)
	}
}

func TestUpdate_APanelPickedBeforeTheFirstListKeepsTheFocus(t *testing.T) {
	m := press(t, sized(t, 140, 42), "2")

	m, _ = update(t, m, list(inEachPanel(1)...))

	if at, found := m.current(); !found || at.Target != "other-00" || m.focus != othersPane {
		t.Errorf("%q is selected, found: %t, and %d has the focus; want other-00, in Other agents", at.Target, found, m.focus)
	}
}

func TestUpdate_AStartShownWhileDockerListsNothingIsNeverTheSelectedAgent(t *testing.T) {
	all := inEachPanel(1)
	m := shown(t, 140, 42, all...)
	m = m.withStart(start{agent: ng.Agent{Target: "boss", Kind: ng.OrchestratorKind, Harness: "fake"}})

	m, _ = update(t, m, agentsMsg{WatchUpdate: agent.WatchUpdate{Problem: &ng.Diagnostic{Summary: "Docker is not running"}}})

	if at, found := m.current(); found {
		t.Errorf("%q is selected, want nothing while orchestrator-00 is not listed", at.Target)
	}
	if m, _ = update(t, m, list(all...)); m.selected != "orchestrator-00" {
		t.Errorf("%q is selected once Docker lists again, want orchestrator-00", m.selected)
	}
}

func TestDraw_TheTopBarSaysWhatKeepsAgentsFromBeingWokenWithItsFixFirst(t *testing.T) {
	missing := ng.Diagnostic{Summary: "ng run is not running, so a message wakes no agent", Fix: "ng setup"}
	held := map[string]ng.Diagnostic{"ng-125": {Detail: "Its prompt holds text that was not sent."}}
	tests := []struct {
		name   string
		waking ng.WakingReport
		width  int
		want   string
	}{
		{name: "nothing is wrong", waking: ng.WakingReport{Runner: ng.RunnerRunning}, width: 160, want: `Workers +\?  1 blocked .* run ●`},
		{name: "ng run is down", waking: ng.WakingReport{Runner: ng.RunnerMissing, Problems: []ng.Diagnostic{missing}}, width: 160, want: `Workers   Run ng setup: ng run is not running, so a message wakes no agent .* run ○`},
		{name: "in a narrow window the fix is left", waking: ng.WakingReport{Runner: ng.RunnerMissing, Problems: []ng.Diagnostic{missing}}, width: 80, want: `Workers   Run ng setup: .*…`},
		{name: "the selected agent is held", waking: ng.WakingReport{Runner: ng.RunnerRunning, Held: held}, width: 160, want: `Workers   Its prompt holds text that was not sent\.`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := update(t, sized(t, tt.width, 30), agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: someAgents(t), Waking: tt.waking}})
			m = press(t, m, "j")

			bar, _, _ := strings.Cut(text(m), "\n")

			if !regexp.MustCompile(tt.want).MatchString(bar) {
				t.Errorf("the top bar is %q, want it to match %q", bar, tt.want)
			}
		})
	}
}

func TestDraw_TheTopBarShowsTheWorkersThatRunBesideTheirLimitWhereItCutsNothing(t *testing.T) {
	problem := ng.WakingReport{Problems: []ng.Diagnostic{{Summary: "ng run is not running, so a message wakes no agent", Fix: "ng setup"}}}
	notice := "   Run ng setup: ng run is not running, so a message wakes no agent"
	lights := "docker ●  hub ○  run ○"
	least := lipgloss.Width(" " + " ng " + " Workers" + notice + " " + lights + "  cap 3/6 ")
	tests := []struct {
		name   string
		cap    *ng.WorkerCap
		waking ng.WakingReport
		width  int
		want   string
	}{
		{name: "below the limit", cap: &ng.WorkerCap{Running: 3, Limit: 6}, width: 80, want: lights + "  cap 3/6"},
		{name: "at the limit", cap: &ng.WorkerCap{Running: 6, Limit: 6}, width: 80, want: lights + "  cap 6/6"},
		{name: "above the limit", cap: &ng.WorkerCap{Running: 7, Limit: 6}, width: 80, want: lights + "  cap 7/6"},
		{name: "no worker runs", cap: &ng.WorkerCap{Limit: 6}, width: 80, want: lights + "  cap 0/6"},
		{name: "before ng could count them", width: 80, want: lights},
		{name: "just room beside what keeps agents from being woken", cap: &ng.WorkerCap{Running: 3, Limit: 6}, waking: problem, width: least, want: notice + " " + lights + "  cap 3/6"},
		{name: "a cell too few", cap: &ng.WorkerCap{Running: 3, Limit: 6}, waking: problem, width: least - 1, want: lights},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := update(t, sized(t, tt.width, 24), agentsMsg{WatchUpdate: agent.WatchUpdate{Cap: tt.cap, Waking: tt.waking}})

			bar, _, _ := strings.Cut(text(m), "\n")

			if !strings.HasSuffix(bar, tt.want) || (tt.waking.Problems != nil && !strings.Contains(bar, notice)) {
				t.Errorf("the top bar is %q, want it to end in %q with nothing cut", bar, tt.want)
			}
		})
	}
}

func TestDraw_TheTopBarShowsNoCountBeforeDockerAnswers(t *testing.T) {
	if bar, _, _ := strings.Cut(text(sized(t, 160, 30)), "\n"); strings.Contains(bar, "cap") {
		t.Errorf("the top bar is %q before the first list, want no count", bar)
	}
}
