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
	processes := func() string { return commandtest.Docker(t, "container", "top", container, "-o", "pid,args") }
	const watcher = "/usr/bin/tail"

	s := onATerminal(t, home)
	// Only changed cells are drawn, so the terminal is searched for one word at a time.
	s.waitFor(t, "the agent's row", s.text, name)
	s.waitFor(t, "ng to watch the agent", processes, watcher)

	asHarness(t, container, `cd /var/lib/ng-activity && printf '{"state":"blocked","blocked_on":"question","message":"Marmalade?"}' >new-test && mv new-test activity`)
	s.waitFor(t, "the question", s.text, "Marmalade?")
	commandtest.Docker(t, "container", "pause", container)
	s.waitFor(t, "the paused container", s.text, "paused")
	commandtest.Docker(t, "container", "unpause", container)
	s.waitFor(t, "ng to watch the agent again", processes, watcher)
	s.press(t, "q")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng ended with %v; the screen was:\n%s", err, s.text())
	}
	s.waitFor(t, "its watchers to end with it", func() string {
		if !strings.Contains(processes(), watcher) {
			return "none left"
		}
		return ""
	}, "none left")
}
