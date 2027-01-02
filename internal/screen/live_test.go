package screen

import (
	"context"
	"errors"
	"image"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/creack/pty"
	"golang.org/x/term"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
	"github.com/northgain/cli/internal/terminaltest"
)

const (
	// takesMouse is tmux asking its terminal for the mouse.
	takesMouse = "\x1b[?1000h\x1b[?1006h"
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
		{name: "ctrl-b, past tmux", types: "\x02", want: ng.ToHarnessCtrlB},
		{name: "ctrl-b with shift still down", types: "\x1b[98;6u\x1b[66;6u", want: ng.ToHarnessCtrlB + ng.ToHarnessCtrlB},
		{name: "ctrl-alt-b, which tmux passes on", types: "\x1b[98;7u", want: "\x1b\x02"},
		{name: "shift and the keypad's enter", types: "\x1b[57414;2u", want: "\x1b\r"},
		{name: "alt+shift and a sign", types: "\x1b[44:60;4u", want: "\x1b<"},
		{name: "ctrl-c on a Russian keyboard", types: "\x1b[1089::99;5u", want: "\x03"},
		{name: "ctrl-shift-c on a Dvorak keyboard", types: "\x1b[99:67:105;6u", want: "\x03"},
		{name: "ctrl-shift-z on a German keyboard", types: "\x1b[122:90:121;6u", want: "\x1a"},
		{name: "ctrl-alt and a sign", types: "\x1b[47;7u", want: "\x1b\x1f"},
		{name: "the keypad's arrow", types: "\x1b[57419u", want: "\x1b[A"},
		{name: "nothing for a key no harness knows, nor for one that is Docker's", types: "\x1b[57376u\x1b[93;7ux", want: "x"},
		{name: "ctrl-c with caps lock on", types: "\x1b[99;69u", want: "\x03"},
		{name: "an arrow with num lock on", types: "\x1b[1;129A", want: "\x1b[A"},
		{name: "ctrl and a sign", types: "\x1b[47;5u\x1b[45;6u", want: "\x1f\x1f"},
		{name: "alt+shift and a letter", types: "\x1b[98;4u", want: "\x1bB"},
		{name: "a paste is whole and marked as one", types: "\x1b[200~a\rb\x1b[201~", want: "\x1b[200~a\rb\x1b[201~"},
		// The session starts at the 42nd column and the 3rd row of a window with room for the lists.
		{name: "the wheel over the session, where the session has it", types: "\x1b[<64;50;10M", want: "\x1b[<64;9;8M"},
		{name: "the wheel over the lists goes nowhere", types: "\x1b[<64;5;10Mx", want: "x"},
		{name: "a key after the wheel first leaves the history, once", types: "\x1b[<64;50;10Mab", want: "\x1b[<64;9;8M" + ng.BackToLive + "ab"},
		{name: "a paste without the key that detaches Docker", types: "\x1b[200~a\x1b\x1d[201~b\x1b[201~", want: "\x1b[200~a\x1b [201~b\x1b[201~"},
		{name: "a paste after the wheel first leaves the history", types: "\x1b[<64;50;10M\x1b[200~a\x1b[201~", want: "\x1b[<64;9;8M" + ng.BackToLive + "\x1b[200~a\x1b[201~"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := attachedScreen(t, &fakeSession{draws: takesMouse + "marmalade"}, 140, 42)

			s.Press(t, tt.types)

			s.WaitUntil(t, "the agent to be sent "+tt.name, s.ended, func() bool { return len(s.agent.sent()) >= len(tt.want) })
			if got := s.agent.sent(); got != tt.want {
				t.Errorf("the agent was sent %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLive_CtrlBracketGoesBackToTheListAndEndsOnlyTheAttach(t *testing.T) {
	for name, key := range map[string]string{"alone": ng.LeaveKeySent, "with shift still down": "\x1b[93;6u", "on a Russian keyboard": "\x1b[1098::93;5u", "as ctrl-5": "\x1b[53;5u", "as ctrl-5 on a French keyboard": "\x1b[40:53:53;6u"} {
		t.Run(name, func(t *testing.T) {
			s := attachedScreen(t, &fakeSession{draws: "marmalade"}, 80, 24)

			s.leave(t, key)

			s.quit(t)
			if got := s.agent.sent(); got != "" {
				t.Errorf("the agent was sent %q, want nothing", got)
			}
		})
	}
}

func TestLive_AnAgentThatReadsNothingHoldsUpNeitherTheListNorQuitting(t *testing.T) {
	s := attachedScreen(t, &fakeSession{draws: "marmalade", deaf: true}, 80, 24)
	s.Press(t, "\x1b[200~"+strings.Repeat("more than a terminal holds ", 4000)+"\x1b[201~")

	s.leave(t, ng.LeaveKeySent)
	s.WaitUntil(t, "that the paste was not sent", s.ended, s.Shows("did not reach alpha"))

	s.quit(t)
}

func TestLive_WhatIsTypedWhileTheSessionOpensWaitsForIt(t *testing.T) {
	fake := &fakeSession{draws: "marmalade", opens: make(chan struct{})}
	live, _ := opened(t, fake)

	live.key(tea.KeyPressMsg{Code: 'a', Text: "a"})
	live.key(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	time.AfterFunc(20*time.Millisecond, func() { close(fake.opens) })

	sent := time.NewTicker(5 * time.Millisecond)
	defer sent.Stop()
	for end := time.After(10 * time.Second); fake.sent() != "a\x03"; {
		select {
		case <-sent.C:
		case <-end:
			t.Fatalf("the agent was sent %q, want what was typed", fake.sent())
		}
	}
}

func TestLive_AHarnessThatQuitsLeavesTheListUsableAndSaysWhy(t *testing.T) {
	quits := make(chan struct{})
	s := attachedScreen(t, &fakeSession{draws: "marmalade", quits: quits}, 140, 42)

	s.Forget()
	close(quits)
	s.WaitUntil(t, "why it ended", s.ended, s.Shows("Run ng start worker alpha in another terminal: fake quit"))

	s.quit(t)
}

func TestLive_WhatAnAgentDrawsNeverHoldsUpTheScreen(t *testing.T) {
	hold := strings.Repeat("x\x1b[2147483646b\x1b[2147483646X", 100)
	s := attachedScreen(t, &fakeSession{draws: hold + "\r\nmarmalade"}, 80, 24)

	s.leave(t, ng.LeaveKeySent)

	s.quit(t)
}

// opened is a session of 97 columns with fake, and what it tells the screen.
func opened(t *testing.T, fake *fakeSession) (*liveSession, <-chan tea.Msg) {
	t.Helper()
	return openedIn(t.Context(), t, fake)
}

func openedIn(ctx context.Context, t *testing.T, fake *fakeSession) (*liveSession, <-chan tea.Msg) {
	t.Helper()
	told := make(chan tea.Msg, 100)
	var background sync.WaitGroup
	o := sessions{attach: fake.attach, background: &background, send: func(msg tea.Msg) { told <- msg }}
	live, err := o.open(ctx, ng.Agent{Target: "alpha"}, image.Pt(97, 38))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { live.leave(); background.Wait() })
	return live, told
}

// nextOf is the next message of this type.
func nextOf[M tea.Msg](t *testing.T, told <-chan tea.Msg) M {
	t.Helper()
	end := time.After(10 * time.Second)
	for {
		select {
		case msg := <-told:
			if is, ok := msg.(M); ok {
				return is
			}
		case <-end:
			var none M
			t.Fatalf("no %T came", none)
			return none
		}
	}
}

func TestNewEmulator_KeepsNoLinkAndLittleOfWhatScrolledOff(t *testing.T) {
	e := newEmulator(image.Pt(97, 38))
	link := "\x1b]8;;https://example.com/\u009cq\u009b2J\x1b\\"

	if _, err := e.Write([]byte(link + strings.Repeat("marmalade\r\n", 200))); err != nil {
		t.Fatal(err)
	}

	if kept := e.ScrollbackLen(); kept > 1 {
		t.Errorf("it keeps %d lines no one can see", kept)
	}
	if got := e.Render(); strings.Contains(got, "example.com") || !strings.Contains(got, "marmalade") {
		t.Errorf("it drew %d characters, want the text without its link", len(got))
	}
}

func TestNewEmulator_KeepsNoImage(t *testing.T) {
	tests := map[string]string{
		"kitty graphics": "\x1b_Ga=T,f=24,s=1,v=1;/wAA\x1b\\",
		"sixel":          "\x1bP0;1q#1;2;100;0;0#1~-\x1b\\",
	}
	for name, draws := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEmulator(image.Pt(97, 38))

			if _, err := e.Write([]byte("marmalade\r\n" + draws)); err != nil {
				t.Fatal(err)
			}

			if kept := len(e.Images()); kept != 0 {
				t.Errorf("it keeps %d images, which only fill memory since none is drawn", kept)
			}
			if got := e.Render(); !strings.Contains(got, "marmalade") {
				t.Errorf("it drew %q, want the text before the image", got)
			}
		})
	}
}

func TestShow_ACharacterSplitOverTwoReadsIsDrawnWhole(t *testing.T) {
	const accent = "e\u0301"
	// The first read is full, and ends between the letter and its mark.
	for name, before := range map[string]int{"between its letter and its mark": mostRead - 1, "inside its mark": mostRead - 2} {
		t.Run(name, func(t *testing.T) {
			outer, inner, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = outer.Close() }() //nolint:errcheck // the test is over
			if _, err := inner.WriteString(strings.Repeat("\r", before) + accent + "x"); err != nil {
				t.Fatal(err)
			}
			_ = inner.Close() //nolint:errcheck // what was written is still read
			s := &liveSession{shown: newEmulator(image.Pt(97, 38))}

			// A wait already over when it reads, as on a busy machine, misses nothing that has arrived.
			if err := s.show(outer, time.Nanosecond, make(chan struct{}), func(tea.Msg) {}); err != nil {
				t.Fatal(err)
			}

			if got := s.shown.Render(); !strings.Contains(got, accent+"x") {
				t.Errorf("it drew %q, want %q", strings.TrimSpace(got), accent+"x")
			}
		})
	}
}

func TestReadWaiting_ReadsWhatArrivedBeforeAPastDeadlineAndNeverWaits(t *testing.T) {
	for name, arrived := range map[string]string{"the rest of a character": "\u0301x", "nothing": ""} {
		t.Run(name, func(t *testing.T) {
			outer, inner, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = outer.Close(), inner.Close() }() //nolint:errcheck // the test is over
			if _, err := inner.WriteString(arrived); err != nil {
				t.Fatal(err)
			}
			if err := outer.SetReadDeadline(time.Unix(1, 0)); err != nil {
				t.Fatal(err)
			}
			into := make([]byte, 16)

			n := readWaiting(outer, into)

			if got := string(into[:n]); got != arrived {
				t.Errorf("it read %q, want %q", got, arrived)
			}
		})
	}
}

func TestShow_OutputThatNeverPausesIsStillRedrawn(t *testing.T) {
	for name, text := range map[string]string{"letters": "marmalade", "no ASCII at all": "日本語"} {
		t.Run(name, func(t *testing.T) {
			outer, inner, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			var both sync.WaitGroup
			both.Go(func() {
				for err := error(nil); err == nil; {
					_, err = inner.WriteString(strings.Repeat(text, 1000))
				}
			})
			s := &liveSession{shown: newEmulator(image.Pt(97, 38))}
			told := make(chan struct{}, 1)
			both.Go(func() {
				_ = s.show(outer, restOfCharacter, make(chan struct{}), func(tea.Msg) { told <- struct{}{} }) //nolint:errcheck // nothing breaks the emulator here
			})

			select {
			case <-told:
			case <-time.After(10 * time.Second):
				t.Error("the screen was not told of any of it")
			}

			_, _ = outer.Close(), inner.Close() //nolint:errcheck // the test is over
			both.Wait()
		})
	}
}

func TestShow_TextWithoutASCIIIsNotHeldBackForLong(t *testing.T) {
	outer, inner, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	const most = mostRead / 2 / len("日")
	s := &liveSession{shown: newEmulator(image.Pt(97, 38))}
	told := make(chan struct{}, 1)
	var showing sync.WaitGroup
	showing.Go(func() {
		_ = s.show(outer, restOfCharacter, make(chan struct{}), func(tea.Msg) { told <- struct{}{} }) //nolint:errcheck // nothing breaks the emulator here
	})
	defer func() { _ = inner.Close(); showing.Wait(); _ = outer.Close() }() //nolint:errcheck // the test is over

	// Closer together than a character is waited for.
	pace := time.NewTicker(restOfCharacter / 5)
	defer pace.Stop()
	for wrote := 0; ; wrote++ {
		select {
		case <-told:
			return
		case <-pace.C:
			if wrote == most {
				t.Fatalf("%d characters were held back", wrote)
			}
			if _, err := inner.WriteString("日"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestLastCharacter_IsWhatTheNextReadMayAddTo(t *testing.T) {
	for _, tt := range []struct {
		name, output string
		want         int
	}{
		{name: "nothing", output: "", want: 0},
		{name: "a letter", output: "ab", want: 1},
		{name: "a letter and its mark", output: "ae\u0301", want: 3},
		{name: "part of a character", output: "a\xe6\x97", want: 3},
		{name: "no letter before it", output: "日", want: 3},
		{name: "the most that is held back", output: "a" + strings.Repeat("é", mostRead/4-1) + "\xc3", want: mostRead / 2},
		{name: "one byte more", output: "a" + strings.Repeat("é", mostRead/4), want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := lastCharacter([]byte(tt.output)); got != tt.want {
				t.Errorf("it holds back %d bytes, want %d", got, tt.want)
			}
		})
	}
}

func TestLive_WhatIsTypedJustBeforeLeavingReachesTheAgent(t *testing.T) {
	for _, tt := range []struct {
		name  string
		quits bool
	}{{name: "leaving"}, {name: "leaving and quitting at once", quits: true}} {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeSession{draws: "marmalade"}
			ctx, quit := context.WithCancel(t.Context())
			defer quit()
			live, told := openedIn(ctx, t, fake)
			nextOf[drawnMsg](t, told)

			live.key(tea.KeyPressMsg{Code: 'y', Text: "y"})
			live.leave()
			if tt.quits {
				quit()
			}

			if ended := nextOf[endedMsg](t, told); ended.on.lostTyping.Load() || fake.sent() != "y" {
				t.Errorf("the agent was sent %q, and the user is told some was not: %t", fake.sent(), ended.on.lostTyping.Load())
			}
		})
	}
}

func TestUpdate_KeysTypedAsASessionEndsAreNotTheLists(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, someAgents(t)...), "")
	selected := m.selected
	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})
	ended := settledMsg{typed: m.typed}

	m = press(t, m, "j")
	m, _ = update(t, m, ended)
	m = press(t, m, "j")

	if m.selected != selected || !strings.Contains(m.bottomBar(), "fake quit") {
		t.Errorf("the keys moved the selection from %s to %s, and the bar says %q", selected, m.selected, m.bottomBar())
	}
	m, _ = update(t, m, settledMsg{typed: m.typed})
	if m = press(t, m, "j"); m.selected == selected {
		t.Error("the list takes no keys once the user has paused")
	}
}

func TestDraw_WhatTheUsersTerminalWouldObeyIsNotWrittenOut(t *testing.T) {
	const width = 140
	for name, obeyed := range map[string]string{"a control character": "\u009b", "one that turns the text around": "\u202e"} {
		t.Run(name, func(t *testing.T) {
			m := onSession(t, shown(t, width, 42, someAgents(t)...), "")
			if _, err := m.live.shown.Write([]byte("\x1b[Ha" + obeyed + "\x1b[C2J marmalade 日本")); err != nil {
				t.Fatal(err)
			}

			got := m.draw()

			if strings.Contains(got, obeyed) || !strings.Contains(got, "2J marmalade 日本") {
				t.Errorf("it drew %q, want the text without %q", got, obeyed)
			}
			for i, line := range strings.Split(got, "\n") {
				if wide := lipgloss.Width(line); wide != width {
					t.Errorf("line %d is %d cells wide, want %d", i, wide, width)
				}
			}
		})
	}
}

func TestDraw_ACharacterUnderManyMarksIsNotWrittenOut(t *testing.T) {
	const mark, family = "\u0301", "👨\u200d👩\u200d👧\u200d👦"
	m := onSession(t, shown(t, 80, 24, someAgents(t)...), "")
	if _, err := m.live.shown.Write([]byte("\x1b[Ha" + strings.Repeat(mark, 1000) + "marmalade e" + mark + " " + family)); err != nil {
		t.Fatal(err)
	}

	got := m.draw()

	if marks := strings.Count(got, mark); marks != 1 {
		t.Errorf("it wrote out %d marks, want only the one a person can read", marks)
	}
	if !strings.Contains(got, "?marmalade") || !strings.Contains(got, family) {
		t.Errorf("the rest of the line is not drawn as it was:\n%s", got)
	}
}

func TestOutbox_RefusesMoreThanAnyonePastes(t *testing.T) {
	o := &outbox{more: make(chan struct{}, 1)}

	if _, err := o.Write(make([]byte, mostWaiting)); err != nil {
		t.Errorf("Write of the most = %v, want no error", err)
	}
	if _, err := o.Write([]byte("x")); !errors.Is(err, errNeverReads) {
		t.Errorf("Write of one more = %v, want %v", err, errNeverReads)
	}
}

func TestOutbox_TextIsUnsentUntilAllOfItIsWritten(t *testing.T) {
	o := &outbox{more: make(chan struct{}, 1)}
	reads, writes := io.Pipe()
	over := make(chan struct{})
	var sending sync.WaitGroup
	sending.Go(func() { o.sendTo(writes, over) })
	defer func() { close(over); sending.Wait() }()
	if _, err := o.Write([]byte("yes")); err != nil {
		t.Fatal(err)
	}

	first, rest := make([]byte, 1), make([]byte, 2)
	if _, err := io.ReadFull(reads, first); err != nil {
		t.Fatal(err)
	}
	if !o.unsent() {
		t.Error("text only partly read counts as sent")
	}
	if _, err := io.ReadFull(reads, rest); err != nil {
		t.Fatal(err)
	}
	if !o.emptied(over) {
		t.Error("text counts as unsent once all of it was read")
	}
}

func TestUpdate_WhyASessionEndedStartsWithTheCommandInTheSmallestWindow(t *testing.T) {
	long := strings.Repeat("a", 40)
	m := onSession(t, shown(t, 80, 24, listed(long, "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "")
	quit := agent.AttachResult{Diagnostics: []ng.Diagnostic{{Summary: "fake quit, so it stopped", Fix: "ng start worker " + long}}}

	m, _ = update(t, m, endedMsg{on: m.live, why: whyEnded(quit, nil)})

	if got := m.bottomBar(); !strings.Contains(got, "ng start worker "+long+" ") {
		t.Errorf("the bottom bar says %q, want the whole command", got)
	}
}

func TestUpdate_AWindowTooSmallForTheSessionSendsItNothing(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, someAgents(t)...), "")
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 79, Height: 24})
	area := m.sessionArea()

	m, _ = update(t, m, tea.MouseWheelMsg{X: area.Min.X, Y: area.Min.Y, Button: tea.MouseWheelUp})

	if m.live.scrolled {
		t.Error("the wheel reached a session no one can see")
	}
	if m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl}); m.live != nil {
		t.Error("ctrl-] did not leave the session")
	}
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
			m := onSession(t, shown(t, 200, 60, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "")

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
		{name: "beside the list", width: 140, height: 42, want: []string{"╮╭ [3] ng-125 · attached ─", "│ None yet. Press N to start one.     ││ 日本 marmalade ", " ATTACHED   ctrl-] back to the list  Keys go to ng-125."}},
		{name: "between the bars", width: 80, height: 24, want: []string{"?  1 blocked   docker ●  hub ○  run ○\n日本 marmalade\n", " ATTACHED   ctrl-] back to the list  Keys go to ng-125."}},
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
	m, _ = update(t, m, settledMsg{typed: m.typed})
	if got := press(t, m, "k").bottomBar(); strings.Contains(got, "fake quit") {
		t.Errorf("the bottom bar still says %q after a key", got)
	}
}

func TestUpdate_TwoErrorsAreOneLine(t *testing.T) {
	m := onSession(t, shown(t, 140, 24, someAgents(t)...), "")

	m, _ = update(t, m, endedMsg{on: m.live, why: whyEnded(agent.AttachResult{}, errors.Join(errors.New("docker exec failed"), errors.New("docker did not answer")))})

	if got := text(m); strings.Count(got, "\n") != 23 || !strings.Contains(got, "docker exec failed; docker did not answer") {
		t.Errorf("the screen is not 24 lines with both errors:\n%s", got)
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
	return onSessionOf(t, m, &fakeSession{draws: shows + "\x1b[?25h"})
}

// onSessionOf is m attached to its selected agent, whose session is fake.
func onSessionOf(t *testing.T, m model, fake *fakeSession) model {
	t.Helper()
	var background sync.WaitGroup
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); background.Wait() })
	drew := make(chan tea.Msg, 1)
	live := sessions{attach: fake.attach, background: &background, send: func(msg tea.Msg) {
		select {
		case drew <- msg:
		default:
		}
	}}
	m.openSession = func(of ng.Agent, size image.Point) (*liveSession, error) {
		return live.open(ctx, of, size)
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
	deaf  bool
	// It opens once opens is closed, when there is one, and its harness quits once quits is.
	opens, quits chan struct{}

	docker agenttest.Docker
	on     *os.File
	mu     sync.Mutex
	typed  strings.Builder
	over   bool
}

func (f *fakeSession) attach(on *os.File) agent.Attach {
	f.docker = agenttest.Ready(ng.Agent{Target: "alpha", Kind: "worker", Harness: "fake"})
	f.on = on
	return agent.Attach{Kinds: agenttest.Kinds{}, Containers: &f.docker, Status: &f.docker, Terminal: f}
}

func (f *fakeSession) Attach(ctx context.Context, _ string) error {
	if f.opens != nil {
		<-f.opens
	}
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

// attachedScreen is the screen on a terminal, attached to alpha, whose session is session.
func attachedScreen(t *testing.T, session *fakeSession, columns, rows uint16) runningScreen {
	t.Helper()
	return attachedScreenWith(t, session, columns, rows, func(*Screen) {})
}

// attachedScreenWith is attachedScreen with what change sets.
func attachedScreenWith(t *testing.T, session *fakeSession, columns, rows uint16, change func(*Screen)) runningScreen {
	t.Helper()
	d := &agenttest.Docker{Listed: []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerRunning)}}
	terminal := terminaltest.Open(t, columns, rows)
	ctx, cancel := context.WithCancel(t.Context())
	s := runningScreen{Terminal: terminal, agent: session, cancel: cancel, ended: make(chan error, 1)}
	var running sync.WaitGroup
	t.Cleanup(func() { cancel(); running.Wait() })
	layouts := &setuptest.Layouts{}
	shows := Screen{
		Watch: agent.Watch{List: agent.List{Containers: d}, Changes: d}, LastLines: agent.LastLines{Screens: d}, Attach: session.attach,
		CheckUpdate: latestRelease(), Version: released,
		ReadLayout: setup.ReadLayout{Layouts: layouts}, SaveLayout: setup.SaveLayout{Layouts: layouts},
		In: terminal.Inner, Out: terminal.Inner, Now: func() time.Time { return time.Date(2026, 12, 24, 10, 18, 4, 0, time.UTC) },
	}
	change(&shows)
	running.Go(func() {
		_, err := shows.Run(ctx)
		s.ended <- err
	})
	s.WaitUntil(t, "the agent's row", s.ended, s.Shows("alpha"))
	s.Press(t, "j")
	s.Press(t, "\r")
	s.WaitUntil(t, "the live session", s.ended, s.Shows("marmalade"))
	return s
}

func (s runningScreen) leave(t *testing.T, key string) {
	t.Helper()
	s.Press(t, key)
	s.WaitUntil(t, "the attach to end", s.ended, s.agent.left)
}

// quit presses q until the screen ends, since the list takes no keys for a moment after a session ended by itself.
func (s runningScreen) quit(t *testing.T) {
	t.Helper()
	again := time.NewTicker(2 * settles)
	defer again.Stop()
	late := time.After(10 * time.Second)
	for {
		s.Press(t, "q")
		select {
		case err := <-s.ended:
			if err != nil {
				t.Errorf("Run() = %v, want no error", err)
			}
			return
		case <-again.C:
		case <-late:
			t.Fatal("the screen did not end")
		}
	}
}

func TestDraw_TheSessionPanelNamesTheTicketAndItsTitle(t *testing.T) {
	for _, tt := range []struct {
		name     string
		attached bool
		want     string
	}{
		{name: "selected", want: "╭ [3] Session · ng-125 · one fetch at a time for each repo's mirror ─"},
		{name: "attached", attached: true, want: "╭ [3] ng-125 · one fetch at a time for each repo's mirror · attached ─"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := shown(t, 140, 42, withTitles(t)...)
			if tt.attached {
				m = onSession(t, m, "marmalade")
			}

			if got := text(m); !strings.Contains(got, tt.want) {
				t.Errorf("the screen does not say %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestDraw_ATitleTooLongForTheSessionPanelIsCutAndTheTicketAndAttachedShow(t *testing.T) {
	want := regexp.MustCompile(`╮╭ \[3\] ng-125 · word[ a-z]*… · attached ─+╮`)

	got := text(onSession(t, shown(t, 110, 24, longTitled()), "marmalade"))

	if !want.MatchString(got) {
		t.Errorf("the session panel's title does not match %s:\n%s", want, got)
	}
}

func TestDraw_InANarrowWindowTheTopBarNamesTheAttachedTicketAndAsMuchOfItsTitleAsFits(t *testing.T) {
	m := onSession(t, shown(t, 80, 24, withTitles(t)...), "marmalade")

	if got, want := strings.Split(text(m), "\n")[0], "  ng  ng-125 · one fetch at a time for…   ?  1 blocked   docker ●  hub ○  run ○"; got != want {
		t.Errorf("the top bar is\n%q\nwant\n%q", got, want)
	}
}

func TestDrag_TheAgentsTerminalTakesTheNewWidthOnlyWhenTheDragEnds(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "")
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd { return nil }

	m, _ = update(t, m, tea.MouseClickMsg{X: leastListsWidth - 1, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	_, during, errDuring := pty.Getsize(m.live.terminal)
	shownDuring := m.live.shown.Width()
	m, _ = update(t, m, tea.MouseReleaseMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	_, after, errAfter := pty.Getsize(m.live.terminal)

	if errDuring != nil || errAfter != nil || during != 97 || shownDuring != 97 || after != 86 || m.live.shown.Width() != 86 {
		t.Errorf("the agent's terminal is %d columns during the drag (%v) and %d after (%v), and ng's copy %d during and %d after; want both 97, then 86",
			during, errDuring, after, errAfter, shownDuring, m.live.shown.Width())
	}
}

func TestDraw_ASessionDuringADragIsCutToItsPanelAndTheScreenStillFitsTheWindow(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), strings.Repeat("x", 97))
	m.saveSizes = func(ng.ScreenLayout) tea.Cmd { return nil }

	m, _ = update(t, m, tea.MouseClickMsg{X: leastListsWidth - 1, Y: 10, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: 59, Y: 10, Button: tea.MouseLeft})

	lines := strings.Split(m.draw(), "\n")
	if len(lines) != 42 {
		t.Fatalf("the screen is %d lines, want 42", len(lines))
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != 140 {
			t.Errorf("line %d is %d cells, want 140: %q", i, got, line)
		}
	}
	for i, line := range strings.Split(text(m), "\n")[1:41] {
		if !strings.HasSuffix(line, "╮") && !strings.HasSuffix(line, "│") && !strings.HasSuffix(line, "╯") {
			t.Errorf("line %d does not end in the session panel's right border: %q", i+1, line)
		}
	}
}
