//go:build docker

package main

import (
	"bytes"
	"crypto/rand"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/git"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// redisImage is a stock image that needs no setting to start, and declares /data for its data, as Redis 8's images no longer do.
const redisImage = "redis:7.4.1-alpine" // redis:v7.4.1

// redisScript answers ready by asking Redis itself.
const redisScript = "#!/bin/sh\nset -eu\ncase \"$1\" in\nready) redis-cli ping | grep -q PONG ;;\n*) echo \"ng-service: no command $1\" >&2; exit 2 ;;\nesac\n"

func TestService_StartsAnswersReadyStopsAndKeepsItsVolume(t *testing.T) {
	name := "ngtest-" + strings.ToLower(rand.Text()[:8]) + "-8"
	checkout := t.TempDir()
	folder := filepath.Join(checkout, "apps", "api", ".ng", "services", name)
	writeFile(t, filepath.Join(folder, ng.ServiceSettingsName), "image = \""+redisImage+"\"\nports = [6379]\n", 0o644)
	writeFile(t, filepath.Join(folder, ng.ServiceScriptName), redisScript, 0o755)
	engine := docker.New(command.Runner{})
	cloneOf(t, checkout, "https://github.com/ngtest/api")
	app := cli.App{Services: newServices(serviceParts{Engine: engine, Files: config.New(t.TempDir(), nil), Locks: lock.New(t.TempDir()), Git: git.New(command.Runner{}), Dir: checkout})}
	created := ng.Service{Repo: ngtest.Repo("https://github.com/ngtest/api"), Name: name}
	// Cleanups run last first, so the container goes before its volume.
	removeAtEnd(t, "volume", "rm", "--force", created.Volume("/data"))
	removeAtEnd(t, "container", "rm", "--force", created.Container())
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
	state, _, err := engine.FindService(t.Context(), created)
	restarted := run("service", "start", name)
	kept := commandtest.Docker(t, "container", "exec", created.Container(), "redis-cli", "get", "kept")

	if !strings.HasSuffix(started, "Started "+created.Named()+".\n") {
		t.Errorf("ng service start printed:\n%s\nwant it to end Started %s.", started, created.Named())
	}
	if want := created.Named() + " is already running.\n"; !strings.HasSuffix(startedAgain, want) || strings.Contains(startedAgain, "Creating") {
		t.Errorf("a second start printed %q, want it only asked whether it is ready, then %q", startedAgain, want)
	}
	if want := "Stopped " + created.Named() + ".\n"; stopped != want || err != nil || state != ng.ContainerStopped {
		t.Errorf("ng service stop printed %q and left the container %q, %v; want %q and the container kept", stopped, state, err, want)
	}
	if !strings.HasSuffix(restarted, "Started "+created.Named()+".\n") || strings.TrimSpace(kept) != "yes" {
		t.Errorf("after a stop and a start, Redis held %q, and start printed:\n%s\nwant the data kept in its volume", kept, restarted)
	}
	labels := commandtest.Docker(t, "volume", "ls", "--filter", "label=ng=1", "--filter", "label=ng.service="+name, "--filter", "label=ng.volume-path=/data", "--quiet")
	if strings.TrimSpace(labels) != created.Volume("/data") {
		t.Errorf("volumes labelled as the service's = %q, want %q", labels, created.Volume("/data"))
	}
}

func TestService_TwoReposRunOneNameAndStoppingOneLeavesTheOther(t *testing.T) {
	name := "ngtest-" + strings.ToLower(rand.Text()[:8]) + "-8"
	src, engine := t.TempDir(), docker.New(command.Runner{})
	var made []ng.Service
	for _, repo := range []string{"api", "web"} {
		address := "https://github.com/ngtest/" + repo
		folder := filepath.Join(src, repo, ".ng", "services", name)
		writeFile(t, filepath.Join(folder, ng.ServiceSettingsName), "image = \""+redisImage+"\"\nports = [6379]\n", 0o644)
		writeFile(t, filepath.Join(folder, ng.ServiceScriptName), redisScript, 0o755)
		cloneOf(t, filepath.Join(src, repo), address)
		service := ng.Service{Repo: ngtest.Repo(address), Name: name}
		removeAtEnd(t, "volume", "rm", "--force", service.Volume("/data"))
		removeAtEnd(t, "container", "rm", "--force", service.Container())
		made = append(made, service)
	}
	app := cli.App{Services: newServices(serviceParts{Engine: engine, Files: config.New(t.TempDir(), nil), Locks: lock.New(t.TempDir()), Git: git.New(command.Runner{}), Dir: src})}
	run := func(want int, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		app.Stdout, app.Stderr = &out, &out
		if code := app.Run(t.Context(), append([]string{"service"}, args...)); code != want {
			t.Fatalf("ng service %s exited %d, want %d:\n%s", strings.Join(args, " "), code, want, out.String())
		}
		return out.String()
	}

	for _, service := range made {
		run(0, "start", name, "--repo", service.Repo.Path())
		commandtest.Docker(t, "container", "exec", service.Container(), "redis-cli", "set", "repo", service.Repo.Path())
	}
	refused := run(1, "stop", name)
	run(0, "stop", name, "--repo", "ngtest/api")

	if want := "github.com/ngtest/api, github.com/ngtest/web"; !strings.Contains(refused, want) {
		t.Errorf("a stop outside a repo printed:\n%s\nwant it to list %s", refused, want)
	}
	for i, want := range []ng.ContainerState{ng.ContainerStopped, ng.ContainerRunning} {
		if state, _, err := engine.FindService(t.Context(), made[i]); err != nil || state != want {
			t.Errorf("%s is %q, %v, want %q", made[i].Container(), state, err, want)
		}
	}
	if kept := commandtest.Docker(t, "container", "exec", made[1].Container(), "redis-cli", "get", "repo"); strings.TrimSpace(kept) != "ngtest/web" {
		t.Errorf("web's Redis holds %q, want its own value", kept)
	}
}
