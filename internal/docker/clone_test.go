//go:build docker

package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

const cloneDir = "/home/agent/api-42"

func TestClone_IsOnTheTicketsBranchWhenTheRemoteHasItElseNewFromTheDefaultBranch(t *testing.T) {
	tests := []struct {
		name string
		// pushed is whether the remote has the ticket's branch.
		pushed bool
		// want is the ref of the remote whose commit the clone is on.
		want string
	}{
		{name: "the remote has the branch", pushed: true, want: "refs/heads/api-42"},
		{name: "the remote lacks the branch", pushed: false, want: "refs/heads/main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			container := clonedContainer(t, tt.pushed)

			if err := New(command.Runner{}).CloneRepo(t.Context(), container, cloneDir, func(string) {}); err != nil {
				t.Fatalf("CloneRepo: %v", err)
			}

			branch := asAgentOutput(t, container, "git", "-C", cloneDir, "symbolic-ref", "--short", "HEAD")
			head := asAgentOutput(t, container, "git", "-C", cloneDir, "rev-parse", "HEAD")
			want := asAgentOutput(t, container, "git", "-C", "/home/agent/remote.git", "rev-parse", tt.want)
			if branch != "api-42" || head != want {
				t.Errorf("clone is on %s at %s, want api-42 at %s, the remote's %s", branch, head, want, tt.want)
			}
		})
	}
}

func TestClone_TheAgentCannotWriteToTheMirror(t *testing.T) {
	mirror := mirrorOnTheMac(t)
	container := clonedContainerOf(t, mirror, false)

	_, err := command.Runner{}.Run(t.Context(), "docker", asAgent(container, "touch", "/mirror/planted")...)

	if err == nil {
		t.Error("the agent wrote to the mirror")
	}
	if _, statErr := os.Stat(filepath.Join(mirror, "planted")); statErr == nil {
		t.Error("the agent's file is in the mirror on the Mac")
	}
}

func TestClone_ARestartKeepsTheCloneAndTheHome(t *testing.T) {
	container := clonedContainer(t, false)
	clone := New(command.Runner{})
	if err := clone.CloneRepo(t.Context(), container, cloneDir, func(string) {}); err != nil {
		t.Fatalf("CloneRepo: %v", err)
	}
	commandtest.Docker(t, asAgent(container, "sh", "-c", "echo work > "+cloneDir+"/unsaved && echo said > ~/conversation")...)
	commandtest.Docker(t, "stop", container)
	commandtest.Docker(t, "start", container)
	waitForLines(t, container, sealedLine, 2)

	var lines []string
	err := clone.CloneRepo(t.Context(), container, cloneDir, func(line string) { lines = append(lines, line) })

	if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "already cloned") {
		t.Errorf("CloneRepo() = %v saying %q, want it to leave the clone alone", err, lines)
	}
	if kept := asAgentOutput(t, container, "cat", cloneDir+"/unsaved", "/home/agent/conversation"); kept != "work\nsaid" {
		t.Errorf("after a restart the agent has %q, want its work and its conversation", kept)
	}
}

func TestClone_ACloneCutShortIsMadeAgainWhole(t *testing.T) {
	container := clonedContainer(t, false)
	commandtest.Docker(t, asAgent(container, "sh", "-c", "mkdir -p "+cloneDir+".partial/.git && echo junk > "+cloneDir+".partial/.git/HEAD")...)

	if err := New(command.Runner{}).CloneRepo(t.Context(), container, cloneDir, func(string) {}); err != nil {
		t.Fatalf("CloneRepo: %v", err)
	}

	if got := asAgentOutput(t, container, "git", "-C", cloneDir, "status", "--porcelain", "--branch"); got != "## api-42" {
		t.Errorf("git status = %q, want a whole clone on api-42 with nothing changed", got)
	}
}

// clonedContainer is a booted agent's container holding a mirror of a repo, and a remote that has moved on since the mirror was made.
// The remote is inside the container, since the firewall lets no test reach a git server on the Mac.
func clonedContainer(t *testing.T, pushed bool) string {
	t.Helper()
	return clonedContainerOf(t, mirrorOnTheMac(t), pushed)
}

func clonedContainerOf(t *testing.T, mirror string, pushed bool) string {
	t.Helper()
	mount, err := readOnlyMount(mirror, mirrorPath)
	if err != nil {
		t.Fatalf("readOnlyMount: %v", err)
	}
	opts := command.Options{Env: map[string]string{"NG_REMOTE": "file:///home/agent/remote.git", "NG_BRANCH": "api-42"}}
	container := runContainerWith(t, baseImage(t), testNetwork(t), opts, []string{"--mount", mount}, containerCapabilities()...)
	waitForLines(t, container, sealedLine, 1)
	moveOn := `git -c safe.directory=/mirror clone --quiet --bare /mirror ~/remote.git && cd ~/remote.git &&
		newer() { git -c user.name=ng -c user.email=ng@example.com commit-tree -p main -m "$1" "main^{tree}"; } &&
		git update-ref refs/heads/main "$(newer newer)"`
	if pushed {
		moveOn += ` && git update-ref refs/heads/api-42 "$(newer pushed)"`
	}
	commandtest.Docker(t, asAgent(container, "bash", "-c", moveOn)...)
	return container
}

// mirrorOnTheMac is a mirror, made by the Mac's git, of a repo with one commit on main.
func mirrorOnTheMac(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	source, mirror := filepath.Join(dir, "source"), filepath.Join(dir, "api.git")
	git := func(args ...string) {
		t.Helper()
		if result, err := (command.Runner{}).Run(t.Context(), "git", args...); err != nil {
			t.Fatalf("git %s: %v", strings.Join(args, " "), result.Explain(err))
		}
	}
	git("init", "--quiet", "--initial-branch", "main", source)
	git("-C", source, "-c", "user.name=ng", "-c", "user.email=ng@example.com", "commit", "--quiet", "--allow-empty", "-m", "first")
	git("clone", "--quiet", "--mirror", source, mirror)
	return mirror
}

func asAgentOutput(t *testing.T, container string, command ...string) string {
	t.Helper()
	return strings.TrimSpace(commandtest.Docker(t, asAgent(container, command...)...))
}
