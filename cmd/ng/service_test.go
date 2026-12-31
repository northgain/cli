//go:build docker

package main

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
)

// redisImage is a stock image that needs no setting to start, and declares /data for its data.
const redisImage = "redis:8-alpine" // redis:v8

// redisScript answers ready by asking Redis itself.
const redisScript = "#!/bin/sh\nset -eu\ncase \"$1\" in\nready) redis-cli ping | grep -q PONG ;;\n*) echo \"ng-service: no command $1\" >&2; exit 2 ;;\nesac\n"

func TestService_StartsAnswersReadyStopsAndKeepsItsVolume(t *testing.T) {
	name := "ngtest-" + strings.ToLower(rand.Text()[:8]) + "-8"
	checkout := t.TempDir()
	folder := filepath.Join(checkout, "apps", "api", ".ng", "services", name)
	writeFile(t, filepath.Join(folder, ng.ServiceSettingsName), "image = \""+redisImage+"\"\nports = [6379]\n", 0o644)
	writeFile(t, filepath.Join(folder, ng.ServiceScriptName), redisScript, 0o755)
	engine := docker.New(command.Runner{})
	app := cli.App{Services: newServices(engine, config.New(t.TempDir(), nil), lock.New(t.TempDir()), checkout)}
	created := ng.Service{Name: name}
	t.Cleanup(func() {
		commandtest.Docker(t, "container", "rm", "--force", created.Container())
		for _, volume := range strings.Fields(commandtest.Docker(t, "volume", "ls", "--quiet", "--filter", "label=ng.service="+name)) {
			commandtest.Docker(t, "volume", "rm", volume)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		app.Stdout, app.Stderr = &out, &out
		if code := app.Run(t.Context(), args); code != 0 {
			t.Fatalf("ng %s exited %d:\n%s", strings.Join(args, " "), code, out.String())
		}
		return out.String()
	}

	started := run("service", "start", name)
	startedAgain := run("service", "start", name)
	commandtest.Docker(t, "container", "exec", created.Container(), "redis-cli", "set", "kept", "yes")
	commandtest.Docker(t, "container", "exec", created.Container(), "redis-cli", "save")
	stopped := run("service", "stop", name)
	state, _, err := engine.FindService(t.Context(), name)
	restarted := run("service", "start", name)
	kept := commandtest.Docker(t, "container", "exec", created.Container(), "redis-cli", "get", "kept")

	if !strings.HasSuffix(started, "Started "+name+".\n") {
		t.Errorf("ng service start printed:\n%s\nwant it to end Started %s.", started, name)
	}
	if want := name + " is already running.\n"; !strings.HasSuffix(startedAgain, want) || strings.Contains(startedAgain, "Creating") {
		t.Errorf("a second start printed %q, want it only asked whether it is ready, then %q", startedAgain, want)
	}
	if want := "Stopped " + name + ".\n"; stopped != want || err != nil || state != ng.ContainerStopped {
		t.Errorf("ng service stop printed %q and left the container %q, %v; want %q and the container kept", stopped, state, err, want)
	}
	if !strings.HasSuffix(restarted, "Started "+name+".\n") || strings.TrimSpace(kept) != "yes" {
		t.Errorf("after a stop and a start, Redis held %q, and start printed:\n%s\nwant the data kept in its volume", kept, restarted)
	}
	labels := commandtest.Docker(t, "volume", "ls", "--filter", "label=ng=1", "--filter", "label=ng.service="+name, "--filter", "label=ng.volume-path=/data", "--quiet")
	if strings.TrimSpace(labels) != created.Volume("/data") {
		t.Errorf("volumes labelled as the service's = %q, want %q", labels, created.Volume("/data"))
	}
}

func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}
