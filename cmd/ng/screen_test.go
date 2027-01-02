//go:build docker

package main

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"charm.land/cvt"

	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestScreen_ShowsAnAgentAsItChangesAndLeavesNothingBehind(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()
	running := func(program string) int {
		return strings.Count(commandtest.Docker(t, "container", "top", container, "-o", "pid,args"), program)
	}
	// Any other ng open on this Mac watches the agent too.
	otherTails, otherCats := running("/usr/bin/tail"), running("/usr/bin/cat")
	watched := func() bool { return running("/usr/bin/tail") > otherTails }

	s := onATerminal(t, home)
	// Only changed cells are drawn, so the terminal is searched for one word at a time.
	s.waitFor(t, "the agent's row", s.Shows(name))
	// Other workers may run on this Mac, so only the limit is sure.
	s.waitFor(t, "the limit on workers", s.Shows("/6"))
	s.waitFor(t, "ng to watch the agent", watched)

	asHarness(t, container, `cd /var/lib/ng-activity && printf '{"state":"blocked","blocked_on":"question","message":"Marmalade?"}' >new-test && mv new-test activity`)
	s.waitFor(t, "the question", s.Shows("Marmalade?"))
	commandtest.Docker(t, "container", "pause", container)
	s.waitFor(t, "the paused container", s.Shows("paused"))
	commandtest.Docker(t, "container", "unpause", container)
	s.waitFor(t, "ng to watch the agent again", watched)
	s.Press(t, "q")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng ended with %v; the screen was:\n%s", err, s.Text())
	}
	s.waitFor(t, "its watchers to end with it", func() bool { return !watched() && running("/usr/bin/cat") <= otherCats })
}

func TestScreen_ALiveSessionShowsWhatTheAgentsOwnTerminalDoes(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()
	inAgent := func(command ...string) string {
		return commandtest.Docker(t, append([]string{"exec", "--user", ng.AgentUser, container}, command...)...)
	}
	tmux := func(of string) string {
		return strings.TrimSpace(inAgent("tmux", "display-message", "-p", "-t", ng.HarnessSession, of))
	}
	quietShell(t, container)

	s := onATerminal(t, home)
	s.waitFor(t, "the agent's row", s.Shows(name))
	attachOnScreen(t, s, name)
	// What is left of 120 columns and 40 rows once the lists, the panel's edges and the bars are drawn.
	const columns, rows = 77, 36
	same := func(columns, rows int) func() bool {
		return func() bool {
			want := strings.TrimRight(inAgent("tmux", "capture-pane", "-p", "-t", ng.HarnessSession), "\n ")
			return tmux("#{pane_width}x#{pane_height}") == fmt.Sprintf("%dx%d", columns, rows) && want != "" && sessionOn(t, s, columns, rows) == want
		}
	}

	s.Press(t, "clear; printf '日本語 ✓ é wide\\n%.0s' 1 2; echo done-wide\r")
	s.waitFor(t, "wide characters to be the same", func() bool {
		return strings.Contains(sessionOn(t, s, columns, rows), "日本語 ✓ é wide\n") && same(columns, rows)()
	})
	s.Press(t, "seq 1 300\r")
	s.waitFor(t, "the end of long output to be the same", func() bool { return strings.Contains(sessionOn(t, s, columns, rows), "\n300") && same(columns, rows)() })

	// Typed while tmux shows its history, where it would take the keys for itself.
	s.Press(t, strings.Repeat("\x1b[<64;60;10M", 6))
	s.waitFor(t, "the wheel to scroll", func() bool { return !strings.Contains(sessionOn(t, s, columns, rows), "\n300") })
	s.Press(t, "echo back-$((40+2))\r")
	s.waitFor(t, "what was typed while scrolled up", func() bool {
		return strings.Contains(sessionOn(t, s, columns, rows), "back-42") && same(columns, rows)()
	})

	s.Press(t, strings.Repeat("\x1b[<64;60;10M", 6))
	s.waitFor(t, "the wheel to scroll again", func() bool { return tmux("#{pane_in_mode}") == "1" })
	// Beside the lists, the key gives the list the keys and the session stays attached, still scrolled up.
	screen := func() string { width, height := s.Size(t); return sessionOn(t, s, width, height) }
	s.Press(t, ng.LeaveKeySent)
	s.waitFor(t, "the list to take the keys while scrolled up", func() bool {
		return strings.Contains(screen(), "0-2 panel") && inAgent("tmux", "list-clients") != ""
	})
	s.Press(t, "\r")
	s.waitFor(t, "the session to take the keys again", func() bool { return strings.Contains(screen(), "ATTACHED") })
	s.Press(t, "echo again-$((40+2))\r")
	s.waitFor(t, "what was typed after coming back", func() bool {
		return strings.Contains(sessionOn(t, s, columns, rows), "again-42") && same(columns, rows)()
	})
	s.Press(t, "cat -v\r\x02d\r")
	s.waitFor(t, "ctrl-b and the key after it", func() bool { return strings.Contains(sessionOn(t, s, columns, rows), "^Bd") })
	s.Press(t, "\x1b[200~pasted\x02d\x1b[201~\r")
	s.waitFor(t, "a paste, whole and without marks for a program that asked for none", func() bool { return strings.Contains(sessionOn(t, s, columns, rows), "\npasted^Bd") })
	s.Press(t, "\x03")

	s.Forget()
	s.Resize(t, 100, 30)
	s.waitFor(t, "a small window to be the same", same(100, 28))
	// With no room for the session beside the lists, the key ends the attach, even one left scrolled up.
	s.Press(t, strings.Repeat("\x1b[<64;60;10M", 6))
	s.waitFor(t, "the wheel to scroll in a small window", func() bool { return tmux("#{pane_in_mode}") == "1" })
	s.Press(t, ng.LeaveKeySent)
	s.waitFor(t, "ng to leave while scrolled up", func() bool { return inAgent("tmux", "list-clients") == "" })
	s.Press(t, "\r")
	s.waitFor(t, "the session again", func() bool { return inAgent("tmux", "list-clients") != "" })
	s.Press(t, "echo fresh-$((40+2))\r")
	s.waitFor(t, "what was typed after attaching again", func() bool {
		return strings.Contains(sessionOn(t, s, 100, 28), "fresh-42") && same(100, 28)()
	})
	s.Press(t, ng.LeaveKeySent)
	s.waitFor(t, "tmux to be left by ng", func() bool { return inAgent("tmux", "list-clients") == "" })
	s.Press(t, "q")
	if err := s.exited(t); err != nil {
		t.Fatalf("ng ended with %v; the screen was:\n%s", err, s.Text())
	}
	if tmux("#{session_name}") != ng.HarnessSession {
		t.Error("the agent's session ended with ng")
	}
}

func TestScreen_ALiveSessionDrawsInAsManyColoursAsTheTerminalShows(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()
	quietShell(t, container)
	// A colour no theme of ng's uses, so only the session can have sent it.
	const fullColor = "38;2;1;2;3"
	tests := []struct {
		name     string
		terminal []string
		want     bool
	}{
		{name: "full colour where the terminal shows it", terminal: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, want: true},
		{name: "256 colours where it does not", terminal: []string{"TERM=xterm-256color"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := onATerminalOf(t, tt.terminal, home)
			s.waitFor(t, "the agent's row", s.Shows(name))
			attachOnScreen(t, s, name)
			// Split by printf, so the keys echoed back hold neither the colour nor the word.
			s.Press(t, `printf '\033[38;2;%d;2;3m%s-%s\033[0m\n' 1 colour shown`+"\r")
			s.waitFor(t, "the coloured word", s.Shows("colour-shown"))

			if got := strings.Contains(s.Text(), fullColor); got != tt.want {
				t.Errorf("the terminal was sent %s: %t, want %t; it was sent:\n%q", fullColor, got, tt.want, s.Text())
			}
			s.Press(t, ng.LeaveKeySent)
			s.Press(t, "q")
			if err := s.exited(t); err != nil {
				t.Fatalf("ng ended with %v; the screen was:\n%s", err, s.Text())
			}
		})
	}
}

// quietShell puts a shell in the harness's place, so a test says what is drawn. It shows no prompt and echoes keys as a harness does.
func quietShell(t *testing.T, container string) {
	t.Helper()
	commandtest.Docker(t, "exec", "--user", ng.AgentUser, container, "tmux", "respawn-pane", "-k", "-t", ng.HarnessSession, "env PS1= bash --norc --noprofile")
}

// attachOnScreen selects this agent and attaches to it. Another agent on this Mac can be listed first, and must never get the test's keys.
func attachOnScreen(t *testing.T, s *shownNG, name string) {
	t.Helper()
	title := func() string {
		columns, rows := s.Size(t)
		_, after, _ := strings.Cut(sessionOn(t, s, columns, rows), "[3] ")
		title, _, _ := strings.Cut(after, " ─")
		return title
	}
	for title() != "Session · "+name {
		before := title()
		s.Press(t, "j")
		s.waitFor(t, "the next agent to be selected", func() bool { return title() != before })
	}
	s.Press(t, "\r")
	s.waitFor(t, "the session of "+name, func() bool { return title() == name+" · attached" })
}

// sessionOn is the text of the live session on ng's screen, read as a person would see it: what ng drew, put on a terminal.
func sessionOn(t *testing.T, s *shownNG, columns, rows int) string {
	t.Helper()
	width, height := s.Size(t)
	user := cvt.NewEmulator(width, height)
	go func() { _, _ = io.Copy(io.Discard, user) }() //nolint:errcheck // it ends when the emulator is closed
	defer func() { _ = user.Close() }()              //nolint:errcheck // nothing more is read
	if _, err := user.Write([]byte(s.Text())); err != nil {
		t.Fatal(err)
	}
	left, top := 0, (height-rows)/2
	if columns < width {
		left = width - columns - 2
	}
	var lines []string
	for y := top; y < top+rows; y++ {
		var line strings.Builder
		for x := left; x < left+columns; {
			cell := user.CellAt(x, y)
			if cell == nil || cell.Width == 0 {
				x++
				continue
			}
			line.WriteString(cell.Content)
			x += cell.Width
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func TestScreen_NgAlonePrintsHelpOnATerminalThatCannotDrawIt(t *testing.T) {
	s := onATerminalOf(t, []string{"TERM=dumb"}, t.TempDir())

	if err := s.exited(t); err != nil {
		t.Fatalf("ng ended with %v; the terminal shows:\n%s", err, s.Text())
	}
	s.waitFor(t, "the help", s.Shows("Usage:"))
	if strings.Contains(s.Text(), "\x1b") {
		t.Errorf("ng sent escape codes to a dumb terminal:\n%q", s.Text())
	}
}
