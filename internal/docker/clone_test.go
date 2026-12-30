//go:build docker

package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

const cloneDir = "/home/agent/api-42"

func TestClone_IsOnTheRemotesDefaultBranchAtItsLatestCommitWithNoOtherBranch(t *testing.T) {
	tests := []struct {
		name string
		// trunk is whether the remote's default branch is now trunk, not the mirror's main.
		trunk bool
		want  string
	}{
		{name: "the default branch the mirror has, though the remote has a branch pushed for the ticket", want: "main"},
		{name: "a default branch the remote changed since the mirror was made", trunk: true, want: "trunk"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			container := clonedContainer(t, true)
			if tt.trunk {
				commandtest.Docker(t, asAgent(container, "sh", "-c", `cd ~/remote.git && git update-ref refs/heads/trunk "$(git -c user.name=ng -c user.email=ng@example.com commit-tree -p main -m trunk "main^{tree}")" && git symbolic-ref HEAD refs/heads/trunk`)...)
			}

			clone(t, container)

			branches := asAgentOutput(t, container, "git", "-C", cloneDir, "for-each-ref", "--format=%(refname:short)", "refs/heads")
			head := asAgentOutput(t, container, "git", "-C", cloneDir, "rev-parse", "HEAD")
			want := asAgentOutput(t, container, "git", "-C", "/home/agent/remote.git", "rev-parse", tt.want)
			if branches != tt.want || head != want {
				t.Errorf("clone has branches %q at %s, want only %s at %s, the remote's", branches, head, tt.want, want)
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

func TestClone_ReadsAMirrorThatBelongsToAnotherUser(t *testing.T) {
	for _, mirror := range []string{ng.FirstMirror, ng.OtherMirrors + "/2"} {
		t.Run(mirror, func(t *testing.T) { readsAnothersMirror(t, mirror) })
	}
}

func readsAnothersMirror(t *testing.T, at string) {
	t.Helper()
	mount, err := readOnlyMount(mirrorOnTheMac(t), "/source")
	if err != nil {
		t.Fatalf("readOnlyMount: %v", err)
	}
	// Docker Desktop shows a mount as owned by whoever reads it, so root copies the mirror as its own, as Linux would show it.
	script := `mkdir -p ` + ng.OtherMirrors + ` && cp -r /source ` + at + ` && chown -R root:root ` + at + ` &&
		su agent -c "git clone --quiet --bare ` + at + ` ~/remote.git && ` + clonePath + ` ` + at + ` ` + cloneDir + `/api file:///home/agent/remote.git https://example.com"`

	said := commandtest.Docker(t, "run", "--rm", "--label", "ng.test=1", "--mount", mount, "--entrypoint", "bash", baseImage(t).Tag(), "-c", script)

	if !strings.Contains(said, "ng-clone: on main") {
		t.Errorf("the clone said %q, want it on main", said)
	}
}

func TestClone_ARestartKeepsTheCloneAndTheHome(t *testing.T) {
	container := clonedContainer(t, false)
	clone(t, container)
	commandtest.Docker(t, asAgent(container, "sh", "-c", "echo work > "+cloneDir+"/unsaved && echo said > ~/conversation")...)
	commandtest.Docker(t, "stop", container)
	commandtest.Docker(t, "start", container)
	waitForLines(t, container, sealedLine, 2)

	said := clone(t, container)

	if !strings.Contains(said, "already cloned") || strings.Count(said, "\n") != 0 {
		t.Errorf("the clone said %q, want it to leave the clone alone", said)
	}
	if kept := asAgentOutput(t, container, "cat", cloneDir+"/unsaved", "/home/agent/conversation"); kept != "work\nsaid" {
		t.Errorf("after a restart the agent has %q, want its work and its conversation", kept)
	}
}

func TestClone_OfARepoWithNoCommitsIsOnItsDefaultBranch(t *testing.T) {
	container := clonedContainer(t, false)
	commandtest.Docker(t, asAgent(container, "sh", "-c", "rm -rf ~/remote.git && git init --quiet --bare --initial-branch trunk ~/remote.git && cp -r ~/remote.git ~/empty.git")...)

	asAgentOutput(t, container, clonePath, "/home/agent/empty.git", cloneDir, "file:///home/agent/remote.git", "https://example.com")

	if got := asAgentOutput(t, container, "git", "-C", cloneDir, "symbolic-ref", "--short", "HEAD"); got != "trunk" {
		t.Errorf("the clone is on %q, want trunk, with no commits", got)
	}
}

func TestClone_OfARemoteEmptiedSinceTheMirrorKeepsNoneOfTheMirrorsCommits(t *testing.T) {
	container := clonedContainer(t, false)
	commandtest.Docker(t, asAgent(container, "sh", "-c", "rm -rf ~/remote.git && git init --quiet --bare --initial-branch main ~/remote.git")...)

	clone(t, container)

	branches := asAgentOutput(t, container, "git", "-C", cloneDir, "for-each-ref", "refs/heads")
	changed := asAgentOutput(t, container, "git", "-C", cloneDir, "status", "--porcelain")
	if branches != "" || changed != "" {
		t.Errorf("the clone has branches %q and changes %q, want neither", branches, changed)
	}
}

func TestClone_ACloneCutShortIsMadeAgainWhole(t *testing.T) {
	container := clonedContainer(t, false)
	commandtest.Docker(t, asAgent(container, "sh", "-c", "mkdir -p ~/.api-42.partial/.git && echo junk > ~/.api-42.partial/.git/HEAD")...)

	clone(t, container)

	if got := asAgentOutput(t, container, "git", "-C", cloneDir, "status", "--porcelain", "--branch"); got != "## main...origin/main" {
		t.Errorf("git status = %q, want a whole clone on main with nothing changed", got)
	}
}

func TestSetGitIdentity_LetsTheAgentCommitAsTheMacsUserAndASecondRunChangesNothing(t *testing.T) {
	container := clonedContainer(t, false)
	clone(t, container)
	identity := ng.GitIdentity{Name: "Dev Eloper", Email: "dev@example.com"}
	for range 2 {
		if err := New(command.Runner{}).SetGitIdentity(t.Context(), container, identity); err != nil {
			t.Fatalf("SetGitIdentity: %v", err)
		}
	}

	asAgentOutput(t, container, "git", "-C", cloneDir, "commit", "--quiet", "--allow-empty", "-m", "work")

	if got := asAgentOutput(t, container, "git", "-C", cloneDir, "log", "-1", "--format=%an <%ae>|%cn <%ce>"); got != "Dev Eloper <dev@example.com>|Dev Eloper <dev@example.com>" {
		t.Errorf("the commit is by %q, want the Mac's name and email as author and committer", got)
	}
	if got := asAgentOutput(t, container, "git", "config", "--global", "--get-all", "user.name"); got != identity.Name {
		t.Errorf("the agent's global user.name is %q, want it once", got)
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
	mount, err := readOnlyMount(mirror, ng.FirstMirror)
	if err != nil {
		t.Fatalf("readOnlyMount: %v", err)
	}
	container := runContainerWith(t, baseImage(t), testNetwork(t), command.Options{}, []string{"--mount", mount}, containerCapabilities()...)
	waitForLines(t, container, sealedLine, 1)
	moveOn := `git clone --quiet --bare /mirror ~/remote.git && cd ~/remote.git &&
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

// clone runs the clone script as CloneRepo does, but from the remote inside the container, and returns what it said.
func clone(t *testing.T, container string) string {
	t.Helper()
	return asAgentOutput(t, container, clonePath, ng.FirstMirror, cloneDir, "file:///home/agent/remote.git", "https://example.com")
}

func asAgentOutput(t *testing.T, container string, command ...string) string {
	t.Helper()
	return strings.TrimSpace(commandtest.Docker(t, asAgent(container, command...)...))
}
