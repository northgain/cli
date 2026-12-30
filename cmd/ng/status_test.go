//go:build docker

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/config"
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
		login   string
		asks    string
		// fails is what the harness signals once a turn ends in an error.
		fails ng.Activity
	}{
		{
			harness: claudecode.Harness{},
			login:   madeUpLogin,
			asks:    "answer: Tea or coffee? (Tea · Coffee)",
			fails:   ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnError, Message: "API Error: 400 the model is out of tea"},
		},
		{
			harness: opencode.Harness{},
			login:   "sk-ant-api03-made-up-for-the-test",
			asks:    "Input needs response",
			// It signals idle after an error, which ng cannot tell from work that is done.
			fails: done,
		},
	}
	for _, tt := range tests {
		t.Run(tt.harness.ID(), func(t *testing.T) {
			t.Parallel()
			engine, home, name, start := newWorker(t, tt.login)
			files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
			if err := files.AddHarness(t.Context(), tt.harness.ID(), false); err != nil {
				t.Fatal(err)
			}
			start.Keychain = agenttest.Keychain{ng.LoginAccount(tt.harness.ID(), ng.ProviderIDs(tt.harness)[0]): tt.login}
			start.Harnesses = []ng.Harness{offlineHarness{onFakeModel{Harness: tt.harness, files: model[tt.harness.ID()]}}}
			startOn(t, start, name, tt.harness.ID())
			a := talkingAgent{engine: engine, name: name}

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

func (a talkingAgent) letAnswer(t *testing.T) {
	t.Helper()
	asHarness(t, ng.Agent{Target: a.name}.Container(), "touch /tmp/answer")
}

// waitFor runs ng ls until it says the agent does what is wanted, and presses keys, when there are any, before each look.
func (a talkingAgent) waitFor(t *testing.T, want ng.Activity, keys ...string) {
	t.Helper()
	var last ng.ListedAgent
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	late := time.After(20 * time.Second)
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
			container := ng.Agent{Target: a.name}.Container()
			shown, err := a.engine.Screen(t.Context(), container, 40)
			t.Fatalf("ng ls says %+v, want %+v; the harness shows (%v):\n%s", last.Activity, want, err, shown)
		}
	}
}

// listedAgent is the agent's row of ng ls --json, and is empty when it has none.
func listedAgent(t *testing.T, engine docker.CLI, name string) ng.ListedAgent {
	t.Helper()
	var out bytes.Buffer
	app := cli.App{Stdout: &out, Stderr: &out, List: agent.List{Containers: engine}}
	if code := app.Run(t.Context(), []string{"ls", "--json"}); code != 0 {
		t.Fatalf("ng ls --json exited %d:\n%s", code, out.String())
	}
	var rows []ng.ListedAgent
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("ng ls --json: %v", err)
	}
	for _, row := range rows {
		if row.Target == name {
			return row
		}
	}
	return ng.ListedAgent{}
}

// TestStart_EveryHarnessDrawsInFullColour starts each harness ng ships, so one that picks 256 colours inside tmux fails here.
func TestStart_EveryHarnessDrawsInFullColour(t *testing.T) {
	const madeUpAPIKey = "sk-ant-api03-made-up-for-the-test"
	logins := map[string]string{
		claudecode.Harness{}.ID(): madeUpLogin,
		opencode.Harness{}.ID():   madeUpAPIKey,
	}
	for _, harness := range harnesses() {
		t.Run(harness.ID(), func(t *testing.T) {
			t.Parallel()
			login, ok := logins[harness.ID()]
			if !ok {
				t.Fatalf("no made-up login for %s: add one its provider takes the shape of", harness.ID())
			}
			_, home, name, start := newWorker(t, login)
			files := config.New(filepath.Join(home, ".config", "ng"), ng.HarnessIDs(harnesses()))
			if err := files.AddHarness(t.Context(), harness.ID(), false); err != nil {
				t.Fatal(err)
			}
			start.Keychain = agenttest.Keychain{ng.LoginAccount(harness.ID(), ng.ProviderIDs(harness)[0]): login}
			startOn(t, start, name, harness.ID())
			container := ng.Agent{Target: name}.Container()
			shown := func() string {
				return commandtest.Docker(t, "exec", "--user", ng.AgentUser, container, "tmux", "capture-pane", "-e", "-p", "-t", ng.HarnessSession)
			}

			poll := time.NewTicker(100 * time.Millisecond)
			defer poll.Stop()
			late := time.After(20 * time.Second)
			for !strings.Contains(shown(), "\x1b[38;2;") && !strings.Contains(shown(), "\x1b[48;2;") {
				select {
				case <-poll.C:
				case <-late:
					t.Fatalf("%s drew no full colour inside tmux; it shows:\n%q", harness.ID(), shown())
				}
			}
		})
	}
}
