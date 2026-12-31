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
	"github.com/northgain/cli/internal/lock"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

// testHub is a hub of the tests' own, named so it never meets the hub of any ng on this machine.
// Its container and store are removed when the test ends; its image is kept, so each test does not build it again.
func testHub(t *testing.T) ng.Hub {
	t.Helper()
	image := docker.HubImage(source.Files())
	image.Repository = "ng-hub-test"
	name := "ng-hub-test-" + strings.ToLower(rand.Text()[:8])
	hub := ng.Hub{Container: name, Volume: name + "-store", Image: image, Version: "(devel)"}
	runner := command.Runner{}
	t.Cleanup(func() {
		if result, err := runner.Run(context.Background(), "docker", "container", "rm", "--force", hub.Container); err != nil {
			t.Errorf("remove %s: %v", hub.Container, result.Explain(err))
		}
		if result, err := runner.Run(context.Background(), "docker", "volume", "rm", "--force", hub.Volume); err != nil {
			t.Errorf("remove %s: %v", hub.Volume, result.Explain(err))
		}
	})
	return hub
}

// testHubs is the tests' own hub, as a start brings it up.
func testHubs(t *testing.T, engine docker.CLI, locks lock.Dir) agent.Hubs {
	t.Helper()
	return agent.Hubs{Hub: testHub(t), Locks: locks, Images: engine, Containers: engine, Store: engine}
}

// bringUp builds the hub's image when it is missing, and makes and starts its container on the agents' network.
func bringUp(t *testing.T, engine docker.CLI, hub ng.Hub) {
	t.Helper()
	ctx := t.Context()
	built, err := engine.ImageExists(ctx, hub.Image)
	if err == nil && !built {
		err = engine.BuildImage(ctx, hub.Image, func(string) {})
	}
	if err == nil {
		err = engine.CreateNetwork(ctx, ng.AgentNetwork)
	}
	if err == nil {
		err = engine.CreateVolume(ctx, hub)
	}
	if err == nil {
		err = engine.CreateHub(ctx, hub)
	}
	if err == nil {
		err = engine.StartContainer(ctx, hub.Container)
	}
	if err != nil {
		t.Fatalf("bring up %s: %v", hub.Container, err)
	}
}

// waitUntilAnswering waits for the hub's own health check to say it answers.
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
			_ = engine.HubLogs(t.Context(), hub.Container, false, func(line string) { logs = append(logs, line) }) //nolint:errcheck // the log only explains the failure
			t.Fatalf("the hub is %+v (%v), want it answering; it logged:\n%s", found, err, strings.Join(logs, "\n"))
		}
	}
}

func TestHub_AnswersAndKeepsItsStoreWhenItsContainerIsMadeAgain(t *testing.T) {
	engine := docker.New(command.Runner{})
	hub := testHub(t)
	bringUp(t, engine, hub)
	waitUntilAnswering(t, engine, hub)
	token := ng.NewSecret("kept-token-" + rand.Text())
	if err := engine.StopContainer(t.Context(), hub.Container); err != nil {
		t.Fatal(err)
	}
	putAgent(t, hub, ng.HubAgent{Target: "kept", Role: ng.RoleWorker}, token)

	if err := engine.RemoveContainer(t.Context(), hub.Container); err != nil {
		t.Fatal(err)
	}
	if err := engine.CreateHub(t.Context(), hub); err != nil {
		t.Fatal(err)
	}
	if err := engine.StartContainer(t.Context(), hub.Container); err != nil {
		t.Fatal(err)
	}
	waitUntilAnswering(t, engine, hub)
	if err := engine.StopContainer(t.Context(), hub.Container); err != nil {
		t.Fatal(err)
	}

	kept, found, err := openCopy(t, hub).AgentByToken(t.Context(), token)
	if err != nil || !found || kept.Target != "kept" {
		t.Errorf("the store made again holds %+v, %t, %v; want the agent put in it before", kept, found, err)
	}
}

// copyOut copies the hub's store out of its stopped container, and says where to.
func copyOut(t *testing.T, hub ng.Hub) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hub.db")
	if result, err := (command.Runner{}).Run(t.Context(), "docker", "container", "cp", hub.Container+":"+ng.HubStoreDir+"/hub.db", path); err != nil {
		t.Fatalf("copy the store out: %v", result.Explain(err))
	}
	return path
}

// openCopy opens a copy of the hub's store, taken out of its stopped container.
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
	engine := docker.New(command.Runner{})
	hub := testHub(t)
	bringUp(t, engine, hub)
	waitUntilAnswering(t, engine, hub)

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
