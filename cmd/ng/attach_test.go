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
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/ng"
)

func TestAttach_CtrlCReachesTheHarnessAndDetachingLeavesTheAgentRunning(t *testing.T) {
	engine, home, name, _ := startedWorker(t, madeUpLogin)
	container := ng.Agent{Target: name}.Container()

	s := attachOnATerminal(t, home, name)
	// tmux draws a space as a cursor move, so the terminal is searched for one word, the agent's folder, and the harness's own screen for the rest.
	s.waitFor(t, "the harness's screen", s.text, "~/"+name)
	s.press(t, "\x03")
	harnessScreen := func() string {
		shown, err := engine.Screen(t.Context(), container, 40)
		if err != nil {
			return err.Error()
		}
		return shown
	}
	s.waitFor(t, "the harness to see Ctrl-C", harnessScreen, "again to exit")
	s.press(t, "\x02d")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng attach ended with %v; the screen was:\n%s", err, s.text())
	}
	if runs, err := engine.HarnessRuns(t.Context(), container); err != nil || !runs {
		t.Errorf("the harness runs: %t, %v; want it running after the detach", runs, err)
	}
}

func TestAttach_HarnessThatQuitsWhileAttachedSaysHowToStartItAgain(t *testing.T) {
	_, home, name, _ := startedWorker(t, madeUpLogin)

	s := attachOnATerminal(t, home, name)
	s.waitFor(t, "the harness's screen", s.text, "~/"+name)
	s.press(t, "\x03")
	s.press(t, "\x03")

	if err := s.exited(t); err != nil {
		t.Fatalf("ng attach ended with %v; the screen was:\n%s", err, s.text())
	}
	s.waitFor(t, "ng to say how to start it again", s.text, "Fix: ng start worker "+name)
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
	container := ng.Agent{Target: name}.Container()
	t.Cleanup(func() {
		if result, err := runner.Run(context.Background(), "docker", "container", "rm", "--force", container); err != nil {
			t.Errorf("remove %s: %v", container, result.Explain(err))
		}
	})
	return engine, home, name, offline(newStart(engine, files, keys, filepath.Join(home, "locks")))
}

// screen is ng attach running as its own process on a pseudo-terminal, and everything it has drawn there.
type screen struct {
	keyboard *os.File
	ng       *exec.Cmd
	done     chan error
	mu       sync.Mutex
	shown    bytes.Buffer
}

func attachOnATerminal(t *testing.T, home, name string) *screen {
	t.Helper()
	keyboard, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = keyboard.Close() }) //nolint:errcheck // the test is over
	if err := pty.Setsize(keyboard, &pty.Winsize{Rows: 40, Cols: 120}); err != nil {
		t.Fatal(err)
	}
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	s := &screen{keyboard: keyboard, done: make(chan error, 1)}
	s.ng = exec.CommandContext(t.Context(), os.Args[0], "attach", name)
	// docker finds Docker Desktop through its own config, which stays in the real home.
	s.ng.Env = []string{runAsNG + "=1", "HOME=" + home, "PATH=" + os.Getenv("PATH"), "DOCKER_CONFIG=" + filepath.Join(realHome, ".docker")}
	s.ng.Stdin, s.ng.Stdout, s.ng.Stderr = terminal, terminal, terminal
	if err := s.ng.Start(); err != nil {
		t.Fatal(err)
	}
	_ = terminal.Close() //nolint:errcheck // ng holds its own copy
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := keyboard.Read(buf)
			s.mu.Lock()
			s.shown.Write(buf[:n])
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	go func() { s.done <- s.ng.Wait() }()
	return s
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown.String()
}

func (s *screen) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := s.keyboard.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// waitFor polls shown, because a test of a real harness cannot be told when it has drawn.
func (s *screen) waitFor(t *testing.T, what string, shown func() string, text string) {
	t.Helper()
	waiting, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	for !strings.Contains(shown(), text) {
		select {
		case err := <-s.done:
			t.Fatalf("ng attach ended with %v before %s; the screen was:\n%s", err, what, s.text())
		case <-waiting.Done():
			t.Fatalf("timed out waiting for %s; the screen was:\n%s", what, s.text())
		case <-poll.C:
		}
	}
}

func (s *screen) exited(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatalf("ng attach did not end after the detach; the screen was:\n%s", s.text())
		return nil
	}
}
