//go:build docker

package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/harness/opencode"
	"github.com/northgain/cli/internal/ng"
)

// TestLogsDiff_ReadAStoppedAgentOfEveryHarnessAndLeaveItStopped pins where each pinned harness saves its conversation,
// so an upgrade that moves it fails here.
func TestLogsDiff_ReadAStoppedAgentOfEveryHarnessAndLeaveItStopped(t *testing.T) {
	model := fakeModel(t)
	for _, harness := range []ng.Harness{claudecode.Harness{}, opencode.Harness{}} {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			engine, home, name, start := newWorkerOn(t, harness)
			start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: harness, files: model[harness.ID()]}}}
			startOn(t, start, name, harness.ID())
			a := talkingAgent{engine: engine, name: name}
			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
			a.say(t, "hello")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.waitFor(t, ng.Activity{State: ng.AgentDone})
			if err := engine.StopContainer(t.Context(), ng.Agent{Target: name}.Container()); err != nil {
				t.Fatalf("StopContainer: %v", err)
			}
			files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
			var out bytes.Buffer
			app := cli.App{Stdout: &out, Stderr: &out,
				Logs: agent.Logs{Kinds: files, Containers: engine, Readers: engine, ReaderList: engine, Secrets: engine, Screens: engine, Harnesses: harnesses(), Now: readerClock},
				Diff: agent.Diff{Kinds: files, Containers: engine, Readers: engine, ReaderList: engine, Secrets: engine, Harnesses: harnesses(), Now: readerClock},
			}

			logsCode := app.Run(t.Context(), []string{"logs", name, "--json"})
			logs := out.String()
			out.Reset()
			diffCode := app.Run(t.Context(), []string{"diff", name})
			diff := out.String()

			var read struct {
				Entries []loggedWords `json:"entries"`
			}
			if err := json.Unmarshal([]byte(logs), &read); logsCode != 0 || err != nil {
				t.Fatalf("ng logs exited %d (%v):\n%s", logsCode, err, logs)
			}
			if !slices.ContainsFunc(read.Entries, func(e loggedWords) bool {
				return e.Speaker == string(ng.SpeakerPerson) && strings.Contains(e.Text, "hello")
			}) {
				t.Errorf("ng logs printed:\n%s\nwant what the person said", logs)
			}
			for _, secret := range []string{madeUpLogin, madeUpAPIKey} {
				if strings.Contains(logs, secret) {
					t.Errorf("ng logs printed the agent's login:\n%s", logs)
				}
			}
			if want := "worker " + name + " clones no repo, so it has no changes to show"; diffCode != 0 || !strings.Contains(diff, want) {
				t.Errorf("ng diff exited %d and printed:\n%s\nwant %q", diffCode, diff, want)
			}
			if state, _, err := engine.FindAgent(t.Context(), name); err != nil || state != ng.ContainerStopped {
				t.Errorf("after the reads the container is %q, %v; want it still stopped", state, err)
			}
			if left := commandtest.Docker(t, "container", "ls", "--all", "--quiet", "--filter", "label=ng.reader-of="+name); left != "" {
				t.Errorf("readers left behind: %q", left)
			}
		})
	}
}

// loggedWords is what ng logs --json says of an entry of words.
type loggedWords struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

// readerClock is before any reader the test makes, so the reads leave every reader to the one that made it.
func readerClock() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
