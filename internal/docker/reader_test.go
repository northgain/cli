//go:build docker

package docker

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

// workedOn is a running agent's container whose clone holds a commit that is not pushed, a change to it and a new file.
func workedOn(t *testing.T) string {
	t.Helper()
	container := clonedContainer(t, false)
	clone(t, container)
	work := `cd ` + cloneDir + ` && git switch --quiet -c api-42 && echo fixed > fix.txt && git add fix.txt &&
		git -c user.name=ng -c user.email=ng@example.com commit --quiet -m "fix the login" &&
		echo half > fix.txt && echo new > notes.md`
	commandtest.Docker(t, asAgent(container, "sh", "-c", work)...)
	return container
}

func TestReader_ListsTheSameLostWorkOfAnAgentThatRunsAndOnceItIsStopped(t *testing.T) {
	container := workedOn(t)
	engine, read := New(command.Runner{}), ng.LostRead(cloneDir, 64<<10)
	parsed := func(printed string) ng.Lost {
		t.Helper()
		repo, err := ng.ParseLost(printed, ng.Clone{Repo: ng.Repo{Name: "github.com/northgain/api"}, Dir: cloneDir})
		if err != nil {
			t.Fatalf("ParseLost: %v", err)
		}
		return ng.LostOf(ng.Agent{}, []ng.RepoLost{repo})
	}

	printed, err := engine.Read(t.Context(), ng.ReadSpec{Container: container, Dir: cloneDir, Command: read})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	running := parsed(printed)
	commandtest.Docker(t, "stop", container)
	reader := createdReader(t, engine, container, cloneDir, read)
	if copied, err := engine.CopyIn(t.Context(), ng.CopySpec{From: container, To: reader, Folder: strings.TrimPrefix(cloneDir, ng.AgentHome+"/"), Most: 64 << 20}); err != nil || copied.CutAt != "" {
		t.Fatalf("CopyIn = %+v, %v; want all of the clone copied", copied, err)
	}
	if printed, err = engine.RunReader(t.Context(), reader); err != nil {
		t.Fatalf("RunReader: %v", err)
	}
	stopped := parsed(printed)

	for state, lost := range map[string]ng.Lost{"running": running, "stopped": stopped} {
		if len(lost.Repos) != 1 || !slices.Equal(lost.Repos[0].Files.Names, []string{" M fix.txt", "?? notes.md"}) ||
			len(lost.Repos[0].Commits.Names) != 1 || !strings.Contains(lost.Repos[0].Commits.Names[0], "fix the login") {
			t.Errorf("%s, it would lose %+v; want both files and the commit", state, lost.Repos)
		}
	}
	if running.ID != stopped.ID {
		t.Errorf("the ID is %s running and %s stopped, want a stop to change nothing that is lost", running.ID, stopped.ID)
	}
	if state := inspectState(t, container); state != "exited" {
		t.Errorf("the agent's container is %q, want it still stopped", state)
	}
}

func TestReader_ReadsTheChangesOfAStoppedAgentAndLeavesItStopped(t *testing.T) {
	container := workedOn(t)
	commandtest.Docker(t, "stop", container)
	engine := New(command.Runner{})

	reader := createdReader(t, engine, container, cloneDir, ng.DiffRead(cloneDir, 64<<10))
	copied, err := engine.CopyIn(t.Context(), ng.CopySpec{From: container, To: reader, Folder: strings.TrimPrefix(cloneDir, ng.AgentHome+"/"), Most: 64 << 20})
	if err != nil || copied.CutAt != "" {
		t.Fatalf("CopyIn = %+v, %v; want all of the clone copied", copied, err)
	}
	printed, err := engine.RunReader(t.Context(), reader)
	if err != nil {
		t.Fatalf("RunReader: %v", err)
	}
	diff, err := ng.ParseDiff(printed, ng.Clone{Repo: ng.Repo{Name: "github.com/northgain/api"}, Dir: cloneDir})

	if err != nil {
		t.Fatalf("ParseDiff: %v", err)
	}
	if !strings.Contains(diff.Commits.Text, "fix the login") || !strings.Contains(diff.Uncommitted.Text, "+half") ||
		!slices.Equal(diff.Untracked.Names, []string{"notes.md"}) || diff.Default != "main" {
		t.Errorf("diff = %+v, want the commit on api-42, the uncommitted edit and notes.md, against main", diff)
	}
	if state := inspectState(t, container); state != "exited" {
		t.Errorf("the agent's container is %q, want it still stopped", state)
	}
	if err := engine.RemoveReader(context.WithoutCancel(t.Context()), reader); err != nil {
		t.Fatalf("RemoveReader: %v", err)
	}
	if there, err := engine.containerNamed(t.Context(), reader); err != nil || there {
		t.Errorf("the reader is there %t (%v), want it removed", there, err)
	}
}

func TestReader_HasNoNetworkAndNoCapabilities(t *testing.T) {
	container := bootedContainer(t)
	commandtest.Docker(t, "stop", container)
	engine := New(command.Runner{})
	look := `cat /proc/self/status | grep CapEff; ls /sys/class/net`

	reader := createdReader(t, engine, container, ng.AgentHome, []string{"/bin/sh", "-c", look})
	printed, err := engine.RunReader(t.Context(), reader)

	if err != nil {
		t.Fatalf("RunReader: %v", err)
	}
	if want := "CapEff:\t0000000000000000\nlo\n"; printed != want {
		t.Errorf("the reader saw %q, want no capabilities and only the loopback interface", printed)
	}
}

// createdReader is a reader of container, made from its image to run command from dir, and removed when the test ends.
func createdReader(t *testing.T, engine CLI, container, dir string, command []string) string {
	t.Helper()
	image, err := engine.ImageOf(t.Context(), container)
	if err != nil {
		t.Fatalf("ImageOf: %v", err)
	}
	reader := uniqueName(t)
	t.Cleanup(func() { cleanup(t, "rm", "--force", reader) })
	spec := ng.ReaderSpec{Name: reader, Image: image, Labels: map[string]string{"ng.test": "1"}, Dir: dir, Command: command}
	if err := engine.CreateReader(t.Context(), spec); err != nil {
		t.Fatalf("CreateReader: %v", err)
	}
	return reader
}

func inspectState(t *testing.T, container string) string {
	t.Helper()
	return strings.TrimSpace(commandtest.Docker(t, "container", "inspect", "--format", "{{.State.Status}}", container))
}
