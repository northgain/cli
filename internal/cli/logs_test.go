package cli

import (
	"archive/tar"
	"bytes"
	"strings"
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
		{name: "a missing agent lists the kinds", args: []string{"logs", "scratch"}, wantCode: exitError},
		{name: "a missing agent as JSON is not found", args: []string{"logs", "scratch", "--json"}, wantCode: exitError},
		{name: "a negative count is misuse", args: []string{"logs", "scratch", "-n", "-1"}, docker: running, wantCode: exitError},
		{name: "a missing name is misuse", args: []string{"logs"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Logs: agent.Logs{
				Kinds: agenttest.Kinds{"worker": {}}, Containers: &docker, Readers: &docker, ReaderList: &docker, Secrets: &docker, Screens: &docker,
				Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// diffPrinted is what the diff read prints for one repo, its files named as the read names them.
func diffPrinted(t *testing.T, files map[string]string) string {
	t.Helper()
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, name := range []string{"default", "commits", "uncommitted", "uncommitted.cut", "untracked"} {
		content, found := files[name]
		if !found {
			continue
		}
		if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "./0/" + name, Size: int64(len(content)), Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.String()
}

func TestRun_Diff(t *testing.T) {
	cloning := ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", OnTicket: false,
		Repos: []ng.Repo{ngtest.Repo("https://github.com/northgain/api"), ngtest.Repo("https://github.com/northgain/web")}}
	clones := cloning.Clones()
	running := readable(ng.ContainerRunning, map[string]string{
		clones[0].Dir: diffPrinted(t, map[string]string{
			"default":         "main",
			"commits":         "commit 1a2b3c\nAuthor: a <a@example.com>\n\n    fix the login with ghp_s3cret\n\ndiff --git a/auth.go b/auth.go\n+return nil\n",
			"uncommitted":     "diff --git a/auth_test.go b/auth_test.go\n+func TestLogin",
			"uncommitted.cut": "",
			"untracked":       "notes.md\x00scratch/out.txt\x00",
		}),
		clones[1].Dir: diffPrinted(t, map[string]string{"default": "main"}),
	})
	running.Labels = cloning.Labels()
	tests := []struct {
		name     string
		args     []string
		docker   agenttest.Docker
		wantCode int
	}{
		{name: "a running agent prints the commits, changes and untracked files of each repo", args: []string{"diff", "scratch"}, docker: running, wantCode: exitOK},
		{name: "a running agent as JSON carries the same facts", args: []string{"diff", "scratch", "--json"}, docker: running, wantCode: exitOK},
		{name: "an agent that clones no repo says so", args: []string{"diff", "scratch"}, docker: readable(ng.ContainerRunning, nil), wantCode: exitOK},
		{name: "a missing agent lists the kinds", args: []string{"diff", "scratch"}, wantCode: exitError},
		{name: "a missing name is misuse", args: []string{"diff"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Diff: agent.Diff{
				Kinds: agenttest.Kinds{"worker": {}}, Containers: &docker, Readers: &docker, ReaderList: &docker, Secrets: &docker,
				Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
