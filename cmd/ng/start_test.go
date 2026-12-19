//go:build docker

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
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
	runner := command.Runner{}
	if arch, err := docker.New(runner).ServerArch(t.Context()); err != nil || arch != ng.BaseImageArch {
		t.Skipf("ng-base's harnesses are built for %s only, and Docker's server is %q (%v)", ng.BaseImageArch, arch, err)
	}
	home := t.TempDir()
	files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
	ready(t, files)
	harness := claudecode.Harness{}.ID()
	keys := agenttest.Keychain{ng.LoginAccount(harness, ng.ProviderIDs(claudecode.Harness{})[0]): madeUpLogin}
	name := "test-" + strings.ToLower(rand.Text()[:8])
	t.Cleanup(func() {
		if result, err := runner.Run(context.Background(), "docker", "container", "rm", "--force", "ng-"+name); err != nil {
			t.Errorf("remove ng-%s: %v", name, result.Explain(err))
		}
	})
	app := func(stdout *bytes.Buffer) cli.App {
		return cli.App{Stdout: stdout, Stderr: stdout, Start: offline(newStart(runner, docker.New(runner), files, keys, filepath.Join(home, "locks")))}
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
	if want := "worker " + name + " is already running.\n"; secondCode != 0 || second.String() != want {
		t.Errorf("a second ng start exited %d and printed %q, want %q", secondCode, second.String(), want)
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
	kindFiles, err := files.KindFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range kindFiles {
		if _, err := files.WriteKindFile(t.Context(), file.Name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(kindFiles[0].Path), "prompt.md")); err != nil {
		t.Fatal(err)
	}
}
