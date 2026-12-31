//go:build docker

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/ng"
)

// A made-up login of the right shape: ready means the harness came up, not that its login works.
const madeUpLogin = "sk-ant-oat01-made-up-for-the-test"

// A made-up API key of the right shape, for a harness that logs in with one.
const madeUpAPIKey = "sk-ant-api03-made-up-for-the-test"

func TestStart_WorkerReachesReadyInARealSandboxAndASecondStartChangesNothing(t *testing.T) {
	_, _, name, start := newWorker(t, madeUpLogin)
	harness := claudecode.Harness{}.ID()
	app := func(stdout *bytes.Buffer) cli.App {
		return cli.App{Stdout: stdout, Stderr: stdout, Start: start}
	}

	var first, second bytes.Buffer
	firstCode := app(&first).Run(t.Context(), []string{"start", "worker", name, "--harness", harness})
	secondCode := app(&second).Run(t.Context(), []string{"start", "worker", name})

	if firstCode != 0 || !strings.Contains(first.String(), "Started worker "+name+".") {
		t.Fatalf("ng start exited %d:\n%s", firstCode, first.String())
	}
	// The check ran curl in the container on its login: a container with no login would have failed the start.
	named := claudecode.Harness{}.Name()
	if !strings.Contains(first.String(), "login of "+named+" could not be checked\n") {
		t.Errorf("ng start did not check the login:\n%s", first.String())
	}
	if strings.Contains(first.String(), madeUpLogin) {
		t.Error("ng start printed the login")
	}
	if want := "worker " + name + " is already running.\n"; secondCode != 0 || !strings.HasSuffix(second.String(), want) || strings.Contains(second.String(), "Starting") {
		t.Errorf("a second ng start exited %d and printed %q, want only its login checked and %q", secondCode, second.String(), want)
	}
}

func TestStart_KindWithItsOwnDockerfileHasTheFilesBesideItInItsAgent(t *testing.T) {
	folder := map[string]ng.ImageFile{
		ng.Dockerfile: {Text: "ARG BASE\nFROM ${BASE}\nCOPY tools/hello /usr/local/bin/hello\n"},
		"tools/hello": {Text: "#!/bin/sh\necho hello from the kind\n", Executable: true},
	}
	image, refused := ng.KindImage("worker", ng.KindFile{}, folder, docker.BaseImage(installs()))
	if refused != nil {
		t.Fatalf("KindImage refused %s", refused.Detail)
	}
	// Registered first, so it runs after the container made from the image is removed.
	t.Cleanup(func() {
		runner := command.Runner{}
		if there, err := docker.New(runner).ImageExists(context.Background(), image); err != nil || !there {
			return
		}
		if result, err := runner.Run(context.Background(), "docker", "image", "rm", image.Tag()); err != nil {
			t.Errorf("remove %s: %v", image.Tag(), result.Explain(err))
		}
	})
	_, home, name, start := newWorker(t, madeUpLogin)
	kind := filepath.Join(home, ".config", "ng", "agents", "worker")
	for name, file := range folder {
		path, mode := filepath.Join(kind, name), os.FileMode(0o600)
		if file.Executable {
			mode = 0o700
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.Text), mode); err != nil {
			t.Fatal(err)
		}
	}
	harness := claudecode.Harness{}.ID()
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: &out, Start: start}

	code := app.Run(t.Context(), []string{"start", "worker", name, "--harness", harness})

	if code != 0 || !strings.Contains(out.String(), "Building the image of worker") {
		t.Fatalf("ng start exited %d, want it to build the kind's image:\n%s", code, out.String())
	}
	container := ng.Agent{Target: name}.Container()
	result, err := command.Runner{}.Run(t.Context(), "docker", "container", "exec", "--user", ng.AgentUser, container, "hello")
	if err != nil || result.Stdout != "hello from the kind\n" {
		t.Errorf("hello in the agent: %q, %v", result.Stdout, result.Explain(err))
	}
}

func TestStart_TicketOfATrackerNotInstalledSaysToInstallIt(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config", "ng")
	files := config.New(configDir, ng.HarnessIDs(harnesses()))
	ready(t, files)
	settings := filepath.Join(configDir, ng.TrackersDir, "github-projects", "ng.toml")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("prefix = \"ng\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	harness := claudecode.Harness{}.ID()
	keys := agenttest.Keychain{ng.LoginAccount(harness, ng.ProviderIDs(claudecode.Harness{})[0]): madeUpLogin}
	engine, dirs := docker.New(command.Runner{}), testDirs(home)
	start := offline(newStart(engine, files, keys, dirs, testHubs(t, engine, dirs.Locks)))
	var stdout, stderr bytes.Buffer
	app := cli.App{Stdout: &stdout, Stderr: &stderr, Start: start}

	code := app.Run(t.Context(), []string{"start", "worker", "ng-125"})

	want := "the github-projects tracker is not installed on this Mac\n"
	if code != 1 || !strings.HasPrefix(stdout.String(), want) || !strings.Contains(stdout.String(), "  Fix: ng setup, then Install tracker\n") {
		t.Errorf("ng start exited %d and printed:\n%s\nwant it to start %q and give the fix ng setup, then Install tracker", code, stdout.String(), want)
	}
}

// offline sends every provider's login check to an address the sandbox refuses, so a test reaches no provider,
// and a made-up login starts with a warning that it could not be checked.
func offline(start agent.Start) agent.Start {
	var checked []ng.Harness
	for _, h := range start.Harnesses {
		checked = append(checked, offlineHarness{h})
	}
	start.Harnesses = checked
	return start
}

type offlineHarness struct {
	ng.Harness
}

func (h offlineHarness) Providers() []ng.Provider {
	providers := h.Harness.Providers()
	for i := range providers {
		providers[i].LoginCheck.URL = "https://10.0.0.1/v1/models"
	}
	return providers
}

func ready(t *testing.T, files config.Files) {
	t.Helper()
	if _, err := files.WriteDefault(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := files.AddHarness(t.Context(), claudecode.Harness{}.ID(), true); err != nil {
		t.Fatal(err)
	}
}

// TestStart_EveryHarnessDrawsInFullColour starts each harness ng ships, so one that draws any of its screen in 256 colours inside tmux fails here.
func TestStart_EveryHarnessDrawsInFullColour(t *testing.T) {
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			_, _, name, start := newWorkerOn(t, harness)
			startOn(t, start, name, harness.ID())
			container := ng.Agent{Target: name}.Container()
			shown := func() string {
				return commandtest.Docker(t, "exec", "--user", ng.AgentUser, container, "tmux", "capture-pane", "-e", "-p", "-t", ng.HarnessSession)
			}

			poll := time.NewTicker(100 * time.Millisecond)
			defer poll.Stop()
			late := time.After(20 * time.Second)
			last := shown()
			for !strings.Contains(last, "\x1b[38;2;") && !strings.Contains(last, "\x1b[48;2;") {
				select {
				case <-poll.C:
				case <-late:
					t.Fatalf("%s drew no full colour inside tmux; it shows:\n%q", harness.ID(), last)
				}
				last = shown()
			}
			if strings.Contains(last, "\x1b[38;5;") || strings.Contains(last, "\x1b[48;5;") {
				t.Errorf("%s drew some of its screen in 256 colours inside tmux:\n%q", harness.ID(), last)
			}
		})
	}
}
