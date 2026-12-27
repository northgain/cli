package screen

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
	"golang.org/x/term"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/terminaltest"
)

const (
	ctrlBracket = "\x1d"
	// takesAll is a harness asking its terminal for the mouse and for pastes to be marked.
	takesAll = "\x1b[?1000h\x1b[?1006h\x1b[?2004h"
)

func TestLive_WhatTheUserTypesReachesTheAgent(t *testing.T) {
	tests := []struct {
		name  string
		types string
		want  string
	}{
		{name: "keys the list would take", types: "jq?1", want: "jq?1"},
		{name: "ctrl-c and escape", types: "\x03\x1b[27u", want: "\x03\x1b"},
		{name: "enter", types: "\r", want: "\r"},
		{name: "shift+enter is a new line", types: "\x1b[13;2u", want: "\x1b\r"},
		{name: "a paste is whole and marked as one", types: "\x1b[200~a\rb\x1b[201~", want: "\x1b[200~a\rb\x1b[201~"},
		// The session starts at the 42nd column and the 3rd row of a window with room for the lists.
		{name: "the wheel over the session, where the session has it", types: "\x1b[<64;50;10M", want: "\x1b[<64;9;8M"},
		{name: "the wheel over the lists goes nowhere", types: "\x1b[<64;5;10Mx", want: "x"},
		{name: "a key after the wheel first leaves the history, once", types: "\x1b[<64;50;10Mab", want: "\x1b[<64;9;8M" + ng.BackToLive + "ab"},
		{name: "a paste after the wheel first leaves the history", types: "\x1b[<64;50;10M\x1b[200~a\x1b[201~", want: "\x1b[<64;9;8M" + ng.BackToLive + "\x1b[200~a\x1b[201~"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := attachedScreen(t, &fakeSession{draws: takesAll + "marmalade"}, 140, 42)

			s.Press(t, tt.types)

			s.WaitUntil(t, "the agent to be sent "+tt.name, s.ended, func() bool { return len(s.agent.sent()) >= len(tt.want) })
			if got := s.agent.sent(); got != tt.want {
				t.Errorf("the agent was sent %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLive_CtrlBracketGoesBackToTheListAndEndsOnlyTheAttach(t *testing.T) {
	s := attachedScreen(t, &fakeSession{draws: "marmalade"}, 140, 42)

	s.Press(t, ctrlBracket)
	s.WaitUntil(t, "the attach to end", s.ended, s.agent.left)
	s.Press(t, "q")

	if err := s.end(t); err != nil {
		t.Errorf("Run() = %v, want no error", err)
	}
	if got := s.agent.sent(); got != "" {
		t.Errorf("the agent was sent %q, want nothing", got)
	}
}

func TestLive_EndingTheScreenNeverWaitsOnAnAgentThatReadsNothing(t *testing.T) {
	s := attachedScreen(t, &fakeSession{draws: "marmalade", deaf: true}, 140, 42)
	s.Press(t, "\x1b[200~"+strings.Repeat("more than a terminal holds ", 4000)+"\x1b[201~")

	s.cancel()

	if err := s.end(t); err == nil {
		t.Error("Run() = nil, want that it was cancelled")
	}
}

func TestLive_AHarnessThatQuitsLeavesTheListUsableAndSaysWhy(t *testing.T) {
	quits := make(chan struct{})
	s := attachedScreen(t, &fakeSession{draws: "marmalade", quits: quits}, 140, 42)

	s.Forget()
	close(quits)
	s.WaitUntil(t, "why it ended", s.ended, s.Shows("Fix: ng start worker alpha"))
	s.Press(t, "q")

	if err := s.end(t); err != nil {
		t.Errorf("Run() = %v, want no error", err)
	}
}

func TestLive_AnAgentWhoseHarnessDoesNotRunSaysHowToStartIt(t *testing.T) {
	s := screenWith(t, &fakeSession{neverRan: true}, 140, 42)

	s.Press(t, "\r")

	s.WaitUntil(t, "how to start it", s.ended, s.Shows("Fix: ng start worker alpha"))
}

func TestLive_TheSessionFitsTheRoomItHasAndFollowsTheWindow(t *testing.T) {
	for _, tt := range []struct {
		name                          string
		width, height, columns, lines int
	}{
		{name: "the smallest window gives it all but the two bars", width: 80, height: 24, columns: 80, lines: 22},
		{name: "a window with the lists beside it gives it the inside of its panel", width: 140, height: 42, columns: 97, lines: 38},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var background sync.WaitGroup
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(func() { cancel(); background.Wait() })
			fake := &fakeSession{}
			m := newModel(nil, func(of ng.Agent, width, height int) (*liveSession, error) {
				return openSession(ctx, &background, fake.attach, of, width, height, func(tea.Msg) {})
			})
			m, _ = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 60})
			m, _ = update(t, m, list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})))
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

			m, _ = update(t, m, tea.WindowSizeMsg{Width: tt.width, Height: tt.height})

			lines, columns, err := pty.Getsize(m.live.terminal)
			if err != nil || columns != tt.columns || lines != tt.lines {
				t.Errorf("the agent's terminal is %dx%d (%v), want %dx%d", columns, lines, err, tt.columns, tt.lines)
			}
			if m.live.shown.Width() != tt.columns || m.live.shown.Height() != tt.lines {
				t.Errorf("what ng draws is %dx%d, want %dx%d", m.live.shown.Width(), m.live.shown.Height(), tt.columns, tt.lines)
			}
		})
	}
}

func TestDraw_ALiveSessionIsBesideTheListOrBetweenTheBars(t *testing.T) {
	for _, tt := range []struct {
		name          string
		width, height int
		want          []string
	}{
		{name: "beside the list", width: 140, height: 42, want: []string{"╮╭ [3] ng-125 · attached ─", "│ northgain/cli                     3 ││ 日本 marmalade ", " ATTACHED   ctrl-] back to the list  Keys go to ng-125."}},
		{name: "between the bars", width: 80, height: 24, want: []string{"?  1 blocked   docker ●\n日本 marmalade\n", " ATTACHED   ctrl-] back to the list  Keys go to ng-125."}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := onSession(t, shown(t, tt.width, tt.height, someAgents(t)...), "日本 marmalade")

			got := text(m)

			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("the screen does not say %q:\n%s", want, got)
				}
			}
			at := m.sessionArea().Min
			if cursor := m.View().Cursor; cursor == nil || cursor.X != at.X+len("日本 marmalade")-2 || cursor.Y != at.Y {
				t.Errorf("the cursor is %+v, want it after what the agent wrote", cursor)
			}
		})
	}
}

func TestUpdate_TheListChangesWhileTheUserTypes(t *testing.T) {
	agents := someAgents(t)
	m := onSession(t, shown(t, 140, 42, agents...), "marmalade")
	live := m.live
	for i := range agents {
		agents[i].Activity = ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion}
	}

	m, _ = update(t, m, list(agents...))

	if got := text(m); m.live != live || !strings.Contains(got, "?  6 blocked") || !strings.Contains(got, "marmalade") {
		t.Errorf("the list did not change beside the session:\n%s", got)
	}
}

func TestUpdate_WhyASessionEndedStaysUntilTheNextKey(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "")

	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})
	m, _ = update(t, m, list(listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentStopped})))

	if got := m.bottomBar(); !strings.Contains(got, "fake quit") {
		t.Errorf("the bottom bar says %q once the list saw the agent stop, want why", got)
	}
	if got := press(t, m, "k").bottomBar(); strings.Contains(got, "fake quit") {
		t.Errorf("the bottom bar still says %q after a key", got)
	}
}

func TestUpdate_TheEndOfASessionTheUserLeftDoesNotEndTheNext(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, someAgents(t)...), "")
	left := m.live
	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	m = onSession(t, m, "")

	m, _ = update(t, m, endedMsg{on: left})

	if m.live == nil {
		t.Error("the new session went with the old one")
	}
}

func TestDraw_AnAttachedUserIsToldTheListFailed(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, someAgents(t)...), "")
	failed := agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: someAgents(t), Problem: &ng.Diagnostic{Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: "too slow"}}}

	m, _ = update(t, m, failed)

	for _, want := range []string{"ctrl-]", "ng could not list the agents"} {
		if got := m.bottomBar(); !strings.Contains(got, want) {
			t.Errorf("the bottom bar says %q, want %q in it", got, want)
		}
	}
}

// onSession is m attached to its selected agent, whose session shows text.
func onSession(t *testing.T, m model, shows string) model {
	t.Helper()
	var background sync.WaitGroup
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); background.Wait() })
	drew := make(chan tea.Msg, 1)
	m.openSession = func(of ng.Agent, width, height int) (*liveSession, error) {
		return openSession(ctx, &background, (&fakeSession{draws: shows + "\x1b[?25h"}).attach, of, width, height, func(msg tea.Msg) {
			select {
			case drew <- msg:
			default:
			}
		})
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	select {
	case msg := <-drew:
		m, _ = update(t, m, msg)
	case <-time.After(10 * time.Second):
		t.Fatal("the session drew nothing")
	}
	return m
}

// fakeSession is an agent called alpha on the terminal the screen opened for it. It draws once, then keeps what it is sent until its attach ends.
type fakeSession struct {
	draws string
	// deaf makes it read nothing, and neverRan makes its harness not run.
	deaf, neverRan bool
	// quits ends its harness when closed.
	quits chan struct{}

	docker agenttest.Docker
	on     *os.File
	mu     sync.Mutex
	typed  strings.Builder
	over   bool
}

func (f *fakeSession) attach(on *os.File) agent.Attach {
	f.docker = agenttest.Ready(ng.Agent{Target: "alpha", Kind: "worker", Harness: "fake"})
	f.docker.Runs = !f.neverRan
	f.on = on
	return agent.Attach{Kinds: agenttest.Kinds{}, Containers: &f.docker, Status: &f.docker, Terminal: f}
}

func (f *fakeSession) Attach(ctx context.Context, _ string) error {
	on := int(f.on.Fd()) // taken once, since it makes the file wait again
	if _, err := term.MakeRaw(on); err != nil {
		return err //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	if _, err := io.WriteString(f.on, f.draws); err != nil {
		return err //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	// Never a read that waits, since one would keep the terminal open after its attach ended, as no process can.
	if err := syscall.SetNonblock(on, true); err != nil {
		return err //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
	}
	look := time.NewTicker(5 * time.Millisecond)
	defer look.Stop()
	defer f.end()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
		case <-f.quits:
			f.docker.Runs, f.docker.Container = false, ng.ContainerStopped
			return nil
		case <-look.C:
			if !f.deaf {
				f.listen(on)
			}
		}
	}
}

func (f *fakeSession) listen(on int) {
	buf := make([]byte, 4096)
	n, err := syscall.Read(on, buf)
	if err != nil || n <= 0 {
		return // nothing was typed since the last look
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.typed.Write(buf[:n])
}

func (f *fakeSession) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.over = true
}

func (f *fakeSession) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.typed.String()
}

func (f *fakeSession) left() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.over
}

type runningScreen struct {
	*terminaltest.Terminal
	agent  *fakeSession
	cancel context.CancelFunc
	ended  chan error
}

// screenWith is the screen on a terminal, listing alpha, whose session is session.
func screenWith(t *testing.T, session *fakeSession, columns, rows uint16) runningScreen {
	t.Helper()
	d := &agenttest.Docker{Listed: []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerRunning)}}
	terminal := terminaltest.Open(t, columns, rows)
	ctx, cancel := context.WithCancel(t.Context())
	s := runningScreen{Terminal: terminal, agent: session, cancel: cancel, ended: make(chan error, 1)}
	var running sync.WaitGroup
	t.Cleanup(func() { cancel(); running.Wait() })
	shows := Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d}, Attach: session.attach,
		In: terminal.Inner, Out: terminal.Inner, Now: func() time.Time { return time.Date(2026, 12, 24, 10, 18, 4, 0, time.UTC) },
	}
	running.Go(func() { s.ended <- shows.Run(ctx) })
	s.WaitUntil(t, "the agent's row", s.ended, s.Shows("alpha"))
	return s
}

func attachedScreen(t *testing.T, session *fakeSession, columns, rows uint16) runningScreen {
	t.Helper()
	s := screenWith(t, session, columns, rows)
	s.Press(t, "\r")
	s.WaitUntil(t, "the live session", s.ended, s.Shows("marmalade"))
	return s
}

func (s runningScreen) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.ended:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the screen did not end")
		return nil
	}
}
