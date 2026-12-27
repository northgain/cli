//go:build docker

package main

import (
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestScreen_ShowsAnAgentAsItChangesAndLeavesNothingBehind(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()
	runs := func(program string) bool {
		return strings.Contains(commandtest.Docker(t, "container", "top", container, "-o", "pid,args"), program)
	}
	watched := func() bool { return runs("/usr/bin/tail") }

	s := onATerminal(t, home)
	// Only changed cells are drawn, so the terminal is searched for one word at a time.
	s.waitFor(t, "the agent's row", s.Shows(name))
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
	s.waitFor(t, "its watchers to end with it", func() bool { return !watched() && !runs("/usr/bin/cat") })
}

func TestScreen_NgAlonePrintsHelpOnATerminalThatCannotDrawIt(t *testing.T) {
	s := onATerminalOf(t, "dumb", t.TempDir())

	if err := s.exited(t); err != nil {
		t.Fatalf("ng ended with %v; the terminal shows:\n%s", err, s.Text())
	}
	s.waitFor(t, "the help", s.Shows("Usage:"))
	if strings.Contains(s.Text(), "\x1b") {
		t.Errorf("ng sent escape codes to a dumb terminal:\n%q", s.Text())
	}
}
