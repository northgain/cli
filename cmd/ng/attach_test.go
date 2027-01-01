//go:build docker

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"os/exec" //nolint:depguard // ng runs as its own process here, on a terminal of its own, as a shell runs it
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/harness/opencode"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/terminaltest"
)

func TestAttach_CtrlCReachesTheHarnessAndDetachingLeavesTheAgentRunning(t *testing.T) {
	engine, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()

	s := onATerminal(t, home, "attach", name)
	// tmux draws a space as a cursor move, so the terminal is searched for one word, the agent's folder, and the harness's own screen for the rest.
	s.waitFor(t, "the harness's screen", s.Shows("~/"+name))
	s.Press(t, "\x03")
	s.waitFor(t, "the harness to see Ctrl-C", func() bool {
		shown, err := engine.Screen(t.Context(), container, ng.ScreenLook{Lines: 40})
		return err == nil && strings.Contains(shown, "again to exit")
	})
	s.Press(t, "\x02d")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng attach ended with %v; the screen was:\n%s", err, s.Text())
	}
	if runs, err := engine.HarnessRuns(t.Context(), container); err != nil || !runs {
		t.Errorf("the harness runs: %t, %v; want it running after the detach", runs, err)
	}
}

func TestAttach_HarnessThatQuitsWhileAttachedSaysHowToStartItAgain(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)

	s := onATerminal(t, home, "attach", name)
	s.waitFor(t, "the harness's screen", s.Shows("~/"+name))
	s.Press(t, "\x03")
	s.Press(t, "\x03")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng attach ended with %v; the screen was:\n%s", err, s.Text())
	}
	s.waitFor(t, "ng to say how to start it again", s.Shows("Fix: ng start worker "+name))
}

func TestAttach_DrawsInAsManyColoursAsTheTerminalShows(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)
	const fullColor, colors256 = "\x1b[38;2;", "\x1b[38;5;"
	tests := []struct {
		name     string
		terminal []string
		want     string
		notWant  string
	}{
		{name: "full colour where the terminal shows it", terminal: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, want: fullColor},
		{name: "256 colours where it does not", terminal: []string{"TERM=xterm-256color"}, want: colors256, notWant: fullColor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := onATerminalOf(t, tt.terminal, home, "attach", name)
			s.waitFor(t, "the harness's screen", s.Shows("~/"+name))
			s.waitFor(t, "a colour", s.Shows(tt.want))
			s.Press(t, "\x02d")

			if err := s.exited(t); err != nil {
				t.Fatalf("ng attach ended with %v; the screen was:\n%s", err, s.Text())
			}
			if tt.notWant != "" && strings.Contains(s.Text(), tt.notWant) {
				t.Errorf("the terminal was sent %q, which it cannot show:\n%q", tt.notWant, s.Text())
			}
		})
	}
}

// startedWorker is a worker running a real harness in a real sandbox with this login, removed when the test ends,
// the home its settings are in, and the start that started it.
func startedWorker(t *testing.T, login string) (engine docker.CLI, home, name string, start agent.Start) {
	t.Helper()
	engine, home, name, start = newWorker(t, login)
	startOn(t, start, name, claudecode.Harness{}.ID())
	return engine, home, name, start
}

func startOn(t *testing.T, start agent.Start, name, harness string) {
	t.Helper()
	var started bytes.Buffer
	app := cli.App{Stdout: &started, Stderr: &started, Start: start}
	if code := app.Run(t.Context(), []string{"start", "worker", name, "--harness", harness}); code != 0 {
		t.Fatalf("ng start exited %d:\n%s", code, started.String())
	}
}

// newWorker is a worker not yet started, with this login: its settings, a name of its own, and its start.
// Its container is removed when the test ends.
func newWorker(t *testing.T, login string) (engine docker.CLI, home, name string, start agent.Start) {
	t.Helper()
	runner := command.Runner{}
	engine = docker.New(runner)
	if arch, err := engine.ServerArch(t.Context()); err != nil || arch != ng.BaseImageArch {
		t.Skipf("ng-base's harnesses are built for %s only, and Docker's server is %q (%v)", ng.BaseImageArch, arch, err)
	}
	home = t.TempDir()
	files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
	ready(t, files)
	harness := claudecode.Harness{}.ID()
	keys := agenttest.Keychain{ng.LoginAccount(harness, ng.ProviderIDs(claudecode.Harness{})[0]): login}
	name = "test-" + strings.ToLower(rand.Text()[:8])
	dirs := testDirs(home)
	// Its hub is made first, so the hub's cleanups run after the agent's container, which is on the hub's network, is gone.
	hubs := testHubs(t, engine, dirs.Locks)
	container := ng.Agent{Target: name}.Container()
	t.Cleanup(func() {
		if result, err := runner.Run(context.Background(), "docker", "container", "rm", "--force", container); err != nil {
			t.Errorf("remove %s: %v", container, result.Explain(err))
		}
	})
	return engine, home, name, offline(newStart(engine, files, keys, dirs, hubs))
}

// newWorkerOn is a worker not yet started, as newWorker makes it, on harness, logged in with a made-up login its provider takes.
func newWorkerOn(t *testing.T, harness ng.Harness) (engine docker.CLI, home, name string, start agent.Start) {
	t.Helper()
	logins := map[string]string{
		claudecode.Harness{}.ID(): madeUpLogin,
		opencode.Harness{}.ID():   madeUpAPIKey,
	}
	login, ok := logins[harness.ID()]
	if !ok {
		t.Fatalf("no made-up login for %s: add one of the shape its provider takes", harness.ID())
	}
	engine, home, name, start = newWorker(t, login)
	files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
	if err := files.AddHarness(t.Context(), harness.ID(), false); err != nil {
		t.Fatal(err)
	}
	start.Keychain = agenttest.Keychain{ng.LoginAccount(harness.ID(), ng.ProviderIDs(harness)[0]): login}
	return engine, home, name, start
}

type shownNG struct {
	*terminaltest.Terminal
	done chan error
}

func onATerminal(t *testing.T, home string, args ...string) *shownNG {
	t.Helper()
	return onATerminalOf(t, []string{"TERM=xterm-256color"}, home, args...)
}

// onATerminalOf runs ng with args on a terminal, whose kind the variables in terminal, such as TERM and COLORTERM, say.
func onATerminalOf(t *testing.T, terminal []string, home string, args ...string) *shownNG {
	t.Helper()
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	s := &shownNG{Terminal: terminaltest.Open(t, 120, 40), done: make(chan error, 1)}
	process := exec.CommandContext(t.Context(), os.Args[0], args...)
	// docker finds Docker Desktop through its own config, which stays in the real home.
	process.Env = append([]string{runAsNG + "=1", "HOME=" + home, "PATH=" + os.Getenv("PATH"), "DOCKER_CONFIG=" + filepath.Join(realHome, ".docker")}, terminal...)
	process.Stdin, process.Stdout, process.Stderr = s.Inner, s.Inner, s.Inner
	// As in a shell, the terminal controls ng's session, so ng is told of a resize.
	process.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { s.done <- process.Wait() }()
	return s
}

func (s *shownNG) waitFor(t *testing.T, what string, holds func() bool) {
	t.Helper()
	s.WaitUntil(t, what, s.done, holds)
}

func (s *shownNG) exited(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatalf("ng did not end; the screen was:\n%s", s.Text())
		return nil
	}
}

// testDirs are a start's folders, all under home.
func testDirs(home string) startDirs {
	return startDirs{Config: filepath.Join(home, ".config", "ng"), Locks: lock.New(filepath.Join(home, "locks")), Mirrors: filepath.Join(home, "repos"), State: config.NewState(home)}
}
