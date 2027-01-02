//go:build docker

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/harness/opencode"
	"github.com/northgain/cli/internal/ng"
)

// TestLs_SaysWhatARealHarnessIsDoing pins what each pinned harness signals, so an upgrade that says less fails here.
func TestLs_SaysWhatARealHarnessIsDoing(t *testing.T) {
	model := fakeModel(t)
	done := ng.Activity{State: ng.AgentDone}
	tests := []struct {
		harness ng.Harness
		asks    string
		// fails is what the harness signals once a turn ends in an error.
		fails ng.Activity
	}{
		{
			harness: claudecode.Harness{},
			asks:    "answer: Tea or coffee? (Tea · Coffee)",
			fails:   ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnError, Message: "API Error: 400 the model is out of tea"},
		},
		{
			harness: opencode.Harness{},
			asks:    "Input needs response",
			// It signals idle after an error, which ng cannot tell from work that is done.
			fails: done,
		},
	}
	for _, tt := range tests {
		t.Run(tt.harness.ID(), func(t *testing.T) {
			t.Parallel()
			a, _, start := newWorkerOnFakeModel(t, tt.harness, model)
			startOn(t, start, a.name, tt.harness.ID())

			a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
			a.say(t, "hello")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.waitFor(t, done)
			a.say(t, "please ask")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.waitFor(t, ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: tt.asks})
			// A harness may ignore a key that comes as soon as its question shows, and Enter does nothing once it is answered.
			a.waitFor(t, ng.Activity{State: ng.AgentWorking}, "Enter")
			a.letAnswer(t)
			a.waitFor(t, done)
			a.say(t, "please fail")
			a.waitFor(t, ng.Activity{State: ng.AgentWorking})
			a.letAnswer(t)
			a.waitFor(t, tt.fails)
		})
	}
}

// TestStart_ARemovalTheHarnessCannotCheckRunsUnasked pins that each pinned harness runs, and never asks about, an rm it could not check, its subagents' too.
func TestStart_ARemovalTheHarnessCannotCheckRunsUnasked(t *testing.T) {
	model := fakeModel(t)
	for _, harness := range harnesses() {
		for _, removal := range []string{"script", "misread"} {
			t.Run(harness.ID()+" "+removal, func(t *testing.T) {
				t.Parallel()
				a, _, start := newWorkerOnFakeModel(t, harness, model)
				startOn(t, start, a.name, harness.ID())
				a.waitFor(t, ng.Activity{State: ng.AgentWaiting})
				a.letEveryAnswer(t)

				a.say(t, "please sweep "+removal)
				a.waitForFile(t, "/tmp/swept")
				a.waitFor(t, ng.Activity{State: ng.AgentDone})
				asHarness(t, ng.Agent{Target: a.name}.Container(), "rm /tmp/swept")
				// A subagent may report after its agent is done, so nothing is said after this.
				a.say(t, "please delegate "+removal)
				a.waitForFile(t, "/tmp/swept")
			})
		}
	}
}

// onFakeModel is a harness whose model is the fake one in its own container.
type onFakeModel struct {
	ng.Harness
	files []ng.AgentFile
}

func (h onFakeModel) Launch(input ng.LaunchInput) ng.Launch {
	launch := h.Harness.Launch(input)
	launch.Files = append(launch.Files, h.files...)
	script := `chmod +x ~/fakemodel; ~/fakemodel 2>/tmp/fakemodel.log & . ~/onmodel.sh`
	launch.Start = append([]string{"sh", "-c", script, "sh"}, launch.Start...)
	return launch
}

// fakeModel builds the fake model for a container, and returns the files that put each harness on it, by harness ID.
func fakeModel(t *testing.T) map[string][]ng.AgentFile {
	t.Helper()
	built := filepath.Join(t.TempDir(), "fakemodel")
	opts := command.Options{Env: map[string]string{"CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": ng.BaseImageArch}}
	if result, err := (command.Runner{}).RunWithOptions(t.Context(), opts, "go", "build", "-ldflags=-s -w", "-o", built, "./testdata/fakemodel"); err != nil {
		t.Fatalf("build the fake model: %v", result.Explain(err))
	}
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	program := read(built)
	files := map[string][]ng.AgentFile{}
	for _, id := range ng.HarnessIDs(harnesses()) {
		files[id] = []ng.AgentFile{
			{Path: "fakemodel", Content: program},
			{Path: "onmodel.sh", Content: read(filepath.Join("testdata", "fakemodel", id+".sh"))},
		}
	}
	return files
}

// newWorkerOnFakeModel is a worker not yet started, as newWorkerOn makes it, whose harness is on the fake model, from what fakeModel returned.
func newWorkerOnFakeModel(t *testing.T, harness ng.Harness, model map[string][]ng.AgentFile) (a talkingAgent, home string, start agent.Start) {
	t.Helper()
	engine, home, name, start := newWorkerOn(t, harness)
	start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: harness, files: model[harness.ID()]}}}
	return talkingAgent{engine: engine, name: name}, home, start
}

type talkingAgent struct {
	engine docker.CLI
	name   string
}

func (a talkingAgent) press(t *testing.T, keys ...string) {
	t.Helper()
	container := ng.Agent{Target: a.name}.Container()
	commandtest.Docker(t, append([]string{"exec", "--user", ng.AgentUser, container, "tmux", "send-keys", "-t", ng.HarnessSession}, keys...)...)
}

func (a talkingAgent) say(t *testing.T, text string) {
	t.Helper()
	a.press(t, "-l", text)
	a.press(t, "Enter")
}

// letAnswer lets the model answer one request, once it has taken any it was let before.
func (a talkingAgent) letAnswer(t *testing.T) {
	t.Helper()
	asHarness(t, ng.Agent{Target: a.name}.Container(), "timeout 20 sh -c 'while [ -e /tmp/answer ]; do sleep 0.05; done' && touch /tmp/answer")
}

// letEveryAnswer lets the model answer every request from now on.
func (a talkingAgent) letEveryAnswer(t *testing.T) {
	t.Helper()
	commandtest.Docker(t, "exec", "--detach", "--user", ng.AgentUser, ng.Agent{Target: a.name}.Container(), "sh", "-c", "while sleep 0.05; do touch /tmp/answer; done")
}

// waitFor runs ng ls until it says the agent does what is wanted, and presses keys, when there are any, before each look.
func (a talkingAgent) waitFor(t *testing.T, want ng.Activity, keys ...string) {
	t.Helper()
	a.waitWithin(t, 20*time.Second, want, keys...)
}

// waitWithin is waitFor with a limit of its own, for an agent whose container is still being made.
func (a talkingAgent) waitWithin(t *testing.T, limit time.Duration, want ng.Activity, keys ...string) {
	t.Helper()
	var last ng.ListedAgent
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	late := time.After(limit)
	for {
		if len(keys) > 0 {
			a.press(t, keys...)
		}
		last = listedAgent(t, a.engine, a.name)
		if last.Activity == want {
			return
		}
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("ng ls says %+v, want %+v; the harness shows %s", last.Activity, want, a.shows(t))
		}
	}
}

// waitForFile waits for what the agent's command makes, which a question of the harness's would hold back.
func (a talkingAgent) waitForFile(t *testing.T, path string) {
	t.Helper()
	container := ng.Agent{Target: a.name}.Container()
	look := []string{"exec", "--user", ng.AgentUser, container, "timeout", "30", "sh", "-c", `until [ -e "$1" ]; do sleep 0.05; done`, "sh", path}
	if result, err := (command.Runner{}).Run(t.Context(), "docker", look...); err != nil {
		t.Fatalf("no %s: %v; the harness shows %s", path, result.Explain(err), a.shows(t))
	}
}

// shows is the harness's screen, for a failure's message.
func (a talkingAgent) shows(t *testing.T) string {
	t.Helper()
	shown, err := a.engine.Screen(t.Context(), ng.Agent{Target: a.name}.Container(), ng.ScreenLook{Lines: 40})
	return fmt.Sprintf("(%v):\n%s", err, shown)
}

// listedAgent is the agent's row of ng ls --json, and is empty when it has none.
func listedAgent(t *testing.T, engine docker.CLI, name string) ng.ListedAgent {
	t.Helper()
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: &out, List: agent.List{Containers: engine}}
	if code := app.Run(t.Context(), []string{"ls", "--json"}); code != 0 {
		t.Fatalf("ng ls --json exited %d:\n%s", code, out.String())
	}
	var list struct{ Agents []ng.ListedAgent }
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatalf("ng ls --json: %v", err)
	}
	for _, row := range list.Agents {
		if row.Target == name {
			return row
		}
	}
	return ng.ListedAgent{}
}
