package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// readNow is when every read in these tests runs.
func readNow() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC) }

// readable is Docker holding the scratch agent in state, with a login and the gh token in its environment.
func readable(state ng.ContainerState, printed map[string]string) agenttest.Docker {
	return agenttest.Docker{
		Container: state, Labels: agenttest.Scratch().Labels(), Printed: printed,
		Env: map[string]string{"ACME_TOKEN": "tok-s3cret", ng.GitTokenEnv: "ghp_s3cret"},
	}
}

func readingOf(docker *agenttest.Docker) agent.Reading {
	return agent.Reading{
		Kinds: agenttest.Kinds{"worker": {}}, Containers: docker, Readers: docker, Cleanup: docker, Inspector: docker,
		Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
	}
}

const conversation = "2048\nperson: fix the login, the token is ghp_s3cret\nagent: I will run the tests.\n" +
	"tool Bash: 1\ntool Read: package api\n"

func TestRun_Logs(t *testing.T) {
	running := readable(ng.ContainerRunning, map[string]string{"/home/agent/scratch": conversation})
	running.Shown = "✓ tests pass\n> \n"
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		wantCode int
	}{
		{name: "a running agent prints its conversation then its screen", args: []string{"logs", "scratch"}, docker: running, wantCode: exitOK},
		{name: "a running agent as JSON carries the same facts", args: []string{"logs", "scratch", "--json"}, docker: running, wantCode: exitOK},
		{name: "the last entries alone", args: []string{"logs", "scratch", "-n", "1"}, docker: running, wantCode: exitOK},
		{
			name:     "a stopped agent prints what it saved and says it has no screen",
			args:     []string{"logs", "scratch"},
			docker:   readable(ng.ContainerStopped, map[string]string{"/home/agent/scratch": "0\nagent: saved before it stopped\n"}),
			wantCode: exitOK,
		},
		{name: "an agent that saved nothing says so", args: []string{"logs", "scratch"}, docker: readable(ng.ContainerRunning, map[string]string{"/home/agent/scratch": "0\n"}), wantCode: exitOK},
		{
			name:     "a conversation all past the size limit says only what was left out",
			args:     []string{"logs", "scratch"},
			docker:   readable(ng.ContainerRunning, map[string]string{"/home/agent/scratch": "900000\n"}),
			wantCode: exitOK,
		},
		{name: "a missing agent lists the kinds", args: []string{"logs", "scratch"}, wantCode: exitError},
		{name: "a missing agent as JSON is not found", args: []string{"logs", "scratch", "--json"}, wantCode: exitError},
		{name: "no entries is misuse", args: []string{"logs", "scratch", "-n", "0"}, docker: running, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Logs: agent.Logs{Reading: readingOf(&docker), Screens: &docker}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_Diff(t *testing.T) {
	cloning := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake",
		Repos: []ng.Repo{ngtest.Repo("https://github.com/northgain/api"), ngtest.Repo("https://github.com/northgain/web")}}
	clones := cloning.Clones()
	running := readable(ng.ContainerRunning, map[string]string{
		clones[0].Dir: agenttest.DiffArchive(map[string]string{
			"default":         "main",
			"commits":         "commit 1a2b3c\nAuthor: a <a@example.com>\n\n    fix the login with ghp_s3cret\n\ndiff --git a/auth.go b/auth.go\n+return nil\n",
			"uncommitted":     "diff --git a/auth_test.go b/auth_test.go\n+func TestLogin",
			"uncommitted.cut": "",
			"untracked":       "notes.md\x00scratch/out.txt\x00two\nlines.txt\x00",
		}),
		clones[1].Dir: agenttest.DiffArchive(map[string]string{"default": "main"}),
	})
	running.Labels = cloning.Labels()
	failing := readable(ng.ContainerRunning, map[string]string{
		clones[0].Dir: agenttest.DiffArchive(map[string]string{"default": "main", "commits.failed": "fatal: bad object HEAD"}),
		clones[1].Dir: agenttest.DiffArchive(map[string]string{"default": "main"}),
	})
	failing.Labels = cloning.Labels()
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		wantCode int
	}{
		{name: "a running agent prints the commits, changes and untracked files of each repo", args: []string{"diff", "scratch"}, docker: running, wantCode: exitOK},
		{name: "a running agent as JSON carries the same facts", args: []string{"diff", "scratch", "--json"}, docker: running, wantCode: exitOK},
		{name: "an agent that clones no repo says so", args: []string{"diff", "scratch"}, docker: readable(ng.ContainerRunning, nil), wantCode: exitOK},
		{name: "a part git could not read says so", args: []string{"diff", "scratch"}, docker: failing, wantCode: exitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Diff: agent.Diff{Reading: readingOf(&docker)}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
