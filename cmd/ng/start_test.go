//go:build docker

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/ng"
)

// A made-up login of the right shape: ready means the harness came up, not that its login works.
const madeUpLogin = "sk-ant-oat01-made-up-for-the-test"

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

func TestStart_KindWithItsOwnDockerfileHasItsToolsInItsAgent(t *testing.T) {
	const dockerfile = "ARG BASE\nFROM ${BASE}\nRUN apt-get update && apt-get install -y --no-install-recommends pandoc && rm -rf /var/lib/apt/lists/*\n"
	image, refused := ng.KindImage("worker", dockerfile, docker.BaseImage(installs()))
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
	if err := os.WriteFile(filepath.Join(home, ".config", "ng", "agents", "worker", ng.Dockerfile), []byte(dockerfile), 0o600); err != nil {
		t.Fatal(err)
	}
	harness := claudecode.Harness{}.ID()
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: &out, Start: start}

	code := app.Run(t.Context(), []string{"start", "worker", name, "--harness", harness})

	if code != 0 || !strings.Contains(out.String(), "Building the image of worker") {
		t.Fatalf("ng start exited %d, want it to build the kind's image:\n%s", code, out.String())
	}
	container := ng.Agent{Target: name}.Container()
	result, err := command.Runner{}.Run(t.Context(), "docker", "container", "exec", "--user", ng.AgentUser, container, "pandoc", "--version")
	if err != nil || !strings.HasPrefix(result.Stdout, "pandoc ") {
		t.Errorf("pandoc in the agent: %q, %v", result.Stdout, result.Explain(err))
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

// ready writes the settings file and the worker kind as ng setup does, with the harness added.
func ready(t *testing.T, files config.Files) {
	t.Helper()
	if _, err := files.WriteDefault(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := files.AddHarness(t.Context(), claudecode.Harness{}.ID(), true); err != nil {
		t.Fatal(err)
	}
	kindFiles, err := files.Kinds().Find(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range kindFiles {
		if _, err := files.Kinds().Apply(t.Context(), file.Name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(kindFiles[0].Path), "agent.toml")); err != nil {
		t.Fatal(err)
	}
}
