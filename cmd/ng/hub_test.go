//go:build docker

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	source "github.com/northgain/cli"
	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

// testHub is a release's hub of the tests' own, named so it never meets the hub of any ng on this machine.
// Its container and store are removed when the test ends; its image is kept, so each test does not build it again.
func testHub(t *testing.T) ng.Hub {
	t.Helper()
	image := docker.HubImage(source.Files())
	image.Repository = "ng-hub-test"
	name := "ng-hub-test-" + strings.ToLower(rand.Text()[:8])
	hub := ng.Hub{Container: name, Volume: name + "-store", Image: image, Version: "v0.0.1", Line: ng.ReleaseHub}
	// Cleanups run last first, so the container goes before the store it uses.
	removeAtEnd(t, "volume", "rm", "--force", hub.Volume)
	removeAtEnd(t, "container", "rm", "--force", hub.Container)
	return hub
}

// removeAtEnd runs docker with args once the test ends, when its own context is already cancelled.
func removeAtEnd(t *testing.T, args ...string) {
	t.Helper()
	t.Cleanup(func() {
		if result, err := (command.Runner{}).Run(context.Background(), "docker", args...); err != nil {
			t.Errorf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
		}
	})
}

func testHubs(t *testing.T, engine docker.CLI, locks lock.Dir) agent.Hubs {
	t.Helper()
	return agent.Hubs{Hub: testHub(t), Locks: locks, Images: engine, Containers: engine, Store: engine}
}

// startedHub starts a worker, which brings its hub up, and waits for the hub to answer.
func startedHub(t *testing.T) (docker.CLI, string, agent.Start) {
	t.Helper()
	engine, _, name, start := newWorker(t, madeUpLogin)
	startOn(t, start, name, claudecode.Harness{}.ID())
	waitUntilAnswering(t, engine, start.Hubs.Hub)
	return engine, name, start
}

func waitUntilAnswering(t *testing.T, engine docker.CLI, hub ng.Hub) {
	t.Helper()
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	late := time.After(90 * time.Second)
	for {
		found, err := engine.FindHub(t.Context(), hub)
		if err == nil && hub.Report(found).State == ng.HubAnswering {
			return
		}
		select {
		case <-poll.C:
		case <-late:
			var logs []string
			_ = engine.HubLogs(t.Context(), hub, false, func(line string) { logs = append(logs, line) }) //nolint:errcheck // the log only explains the failure
			t.Fatalf("the hub is %+v (%v), want it answering; it logged:\n%s", found, err, strings.Join(logs, "\n"))
		}
	}
}

func stopHub(t *testing.T, hubs agent.Hubs) {
	t.Helper()
	if _, err := (agent.HubStop{Hubs: hubs}).Run(t.Context(), agent.HubStopInput{}); err != nil {
		t.Fatal(err)
	}
}

func TestHub_AnswersAndKeepsItsStoreWhenItsContainerIsMadeAgain(t *testing.T) {
	againImage := docker.HubImage(source.Files())
	againImage.Repository = "ng-hub-test-again"
	t.Cleanup(func() {
		if err := docker.New(command.Runner{}).RemoveImage(context.Background(), againImage); err != nil {
			t.Error(err)
		}
	})
	engine, name, start := startedHub(t)
	token := ng.NewSecret("kept-token-" + rand.Text())
	stopHub(t, start.Hubs)
	putAgent(t, start.Hubs.Hub, ng.HubAgent{Target: "kept", Role: ng.RoleWorker}, token)
	// The same files under another repository are another tag, so the next start makes the hub's container again as another ng would.
	again := start
	again.Hubs.Hub.Image = againImage

	startOn(t, again, name, claudecode.Harness{}.ID())
	waitUntilAnswering(t, engine, again.Hubs.Hub)
	stopHub(t, again.Hubs)

	kept, found, err := openCopy(t, again.Hubs.Hub).AgentByToken(t.Context(), token)
	if err != nil || !found || kept.Target != "kept" {
		t.Errorf("the store made again holds %+v, %t, %v; want the agent put in it before", kept, found, err)
	}
}

func copyOut(t *testing.T, hub ng.Hub) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hub.db")
	if result, err := (command.Runner{}).Run(t.Context(), "docker", "container", "cp", hub.Container+":"+ng.HubStoreDir+"/hub.db", path); err != nil {
		t.Fatalf("copy the store out: %v", result.Explain(err))
	}
	return path
}

func openCopy(t *testing.T, hub ng.Hub) *store.Store {
	t.Helper()
	opened, err := store.Open(t.Context(), copyOut(t, hub))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})
	return opened
}

// putAgent puts an agent in the stopped hub's store, which the hub's own user still owns.
func putAgent(t *testing.T, hub ng.Hub, agent ng.HubAgent, token ng.Secret) {
	t.Helper()
	path := copyOut(t, hub)
	copied, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := copied.PutAgent(t.Context(), agent, token); err != nil {
		t.Fatal(err)
	}
	if err := copied.Close(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	header := &tar.Header{Typeflag: tar.TypeReg, Name: "hub.db", Mode: 0o600, Size: int64(len(content)), Uid: 65532, Gid: 65532}
	if err := writer.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	opts := command.Options{Input: archive.String()}
	if result, err := (command.Runner{}).RunWithOptions(t.Context(), opts, "docker", "container", "cp", "--archive", "-", hub.Container+":"+ng.HubStoreDir); err != nil {
		t.Fatalf("copy the store back: %v", result.Explain(err))
	}
}

func TestHub_HoldsNothingOfTheMacNorAnyLogin(t *testing.T) {
	_, _, start := startedHub(t)
	hub := start.Hubs.Hub

	result, err := (command.Runner{}).Run(t.Context(), "docker", "container", "inspect", hub.Container)
	if err != nil {
		t.Fatalf("inspect: %v", result.Explain(err))
	}
	var inspected []struct {
		Config struct {
			Env          []string
			ExposedPorts map[string]any
			User         string
		}
		HostConfig struct {
			Binds           []string
			CapAdd          []string
			CapDrop         []string
			Privileged      bool
			ReadonlyRootfs  bool
			PortBindings    map[string]any
			PublishAllPorts bool
		}
		Mounts []struct {
			Type        string
			Source      string
			Destination string
			Name        string
		}
		NetworkSettings struct {
			Ports map[string][]any
		}
	}
	if err := json.Unmarshal([]byte(result.Stdout), &inspected); err != nil || len(inspected) != 1 {
		t.Fatalf("read the inspect: %v", err)
	}
	c := inspected[0]

	if len(c.Mounts) != 1 || c.Mounts[0].Type != "volume" || c.Mounts[0].Name != hub.Volume || c.Mounts[0].Destination != ng.HubStoreDir || len(c.HostConfig.Binds) > 0 {
		t.Errorf("mounts = %+v and binds %q, want its store's volume alone: no Docker socket and no folder of the Mac", c.Mounts, c.HostConfig.Binds)
	}
	for _, variable := range c.Config.Env {
		name, _, _ := strings.Cut(variable, "=")
		if name != "PATH" {
			t.Errorf("the hub has the variable %s, want none but PATH: no harness login and no gh token", name)
		}
	}
	if len(c.HostConfig.CapAdd) > 0 || !slices.Contains(c.HostConfig.CapDrop, "ALL") || c.HostConfig.Privileged {
		t.Errorf("capabilities added %q, dropped %q, privileged %t; want every one dropped and none added", c.HostConfig.CapAdd, c.HostConfig.CapDrop, c.HostConfig.Privileged)
	}
	if !c.HostConfig.ReadonlyRootfs {
		t.Error("the hub's root can be written, want it read-only")
	}
	if c.Config.User != "65532:65532" {
		t.Errorf("the hub runs as %q, want 65532:65532", c.Config.User)
	}
	opened := 0
	for _, bindings := range c.NetworkSettings.Ports {
		opened += len(bindings)
	}
	if len(c.HostConfig.PortBindings) > 0 || c.HostConfig.PublishAllPorts || opened > 0 {
		t.Errorf("port bindings %v, published %v; want no port opened on the Mac", c.HostConfig.PortBindings, c.NetworkSettings.Ports)
	}
	if result, err := (command.Runner{}).Run(t.Context(), "docker", "container", "exec", hub.Container, "/ng", "hub", "ping"); err != nil {
		t.Errorf("the hub's health check from inside its container: %v", result.Explain(err))
	}
}
