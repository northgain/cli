package claudecode

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/harness/harnesstest"
	"github.com/northgain/cli/internal/ng"
)

func TestProviders_TakeOnlyASetupToken(t *testing.T) {
	tests := []struct {
		name  string
		value string
		ok    bool
	}{
		{name: "a token setup-token gives", value: "sk-ant-oat01-AbC_dEf-123", ok: true},
		{name: "a later version of the token", value: "sk-ant-oat02-AbC", ok: true},
		{name: "an API key", value: "sk-ant-api03-AbC"},
		{name: "a token with a line end", value: "sk-ant-oat01-AbC\n"},
		{name: "a token cut short", value: "sk-ant-oat01-"},
	}
	provider := anthropic(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := provider.Check(ng.NewSecret(tt.value))

			if (err == nil) != tt.ok {
				t.Errorf("Check(%q) = %v, want ok %t", tt.value, err, tt.ok)
			}
		})
	}
}

func TestProviders_AnthropicAloneWhoseDirectionsNameSetupToken(t *testing.T) {
	if ids := ng.ProviderIDs(Harness{}); len(ids) != 1 {
		t.Errorf("providers = %v, want anthropic alone", ids)
	}
	if got := anthropic(t).Directions; !strings.Contains(got, "claude setup-token") {
		t.Errorf("Directions = %q, want it to name claude setup-token", got)
	}
}

func anthropic(t *testing.T) ng.Provider {
	t.Helper()
	provider, found := ng.FindProvider(Harness{}, "anthropic")
	if !found {
		t.Fatal("Claude Code has no anthropic provider")
	}
	return provider
}

func TestProviders_TokenTravelsInClaudeCodesOwnVariable(t *testing.T) {
	if got := anthropic(t).Env; got != "CLAUDE_CODE_OAUTH_TOKEN" {
		t.Errorf("Env = %q, want CLAUDE_CODE_OAUTH_TOKEN", got)
	}
}

func TestLaunch_StartNamesTheModelOnlyWhenThereIsOne(t *testing.T) {
	tests := []struct {
		name  string
		model string
		want  []string
	}{
		{name: "a model", model: "sonnet", want: []string{"claude", "--dangerously-skip-permissions", "--model", "sonnet"}},
		{name: "no model", want: []string{"claude", "--dangerously-skip-permissions"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Harness{}.Launch(ng.LaunchInput{Model: tt.model}).Start

			if !slices.Equal(got, tt.want) {
				t.Errorf("Start = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLaunch_TurnsOffThePromptThatSkippingPermissionsLeavesOn(t *testing.T) {
	launch := Harness{}.Launch(ng.LaunchInput{})

	if got := launch.Env["CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS"]; got != "1" {
		t.Errorf("Env = %v, want it to run an rm it cannot check without asking", launch.Env)
	}
}

func TestLaunch_PassesTheArgsTheSettingsAddAfterItsOwnFlags(t *testing.T) {
	harnesstest.CheckArgs(t, Harness{})
}

func TestLaunch_SendsTheOpeningOnlyAsItStarts(t *testing.T) {
	harnesstest.CheckOpening(t, Harness{})
}

func TestLaunch_ResumeContinuesOnlyASavedConversationOfItsFolder(t *testing.T) {
	tests := []struct {
		name string
		// dir is /home/agent/scratch when empty.
		dir   string
		saved string
		want  string
	}{
		{name: "a saved conversation of a folder with a dot, a plus and an underscore", dir: "/home/agent/scratch/github.com+a_b", saved: "-home-agent-scratch-github-com-a-b", want: "--continue --dangerously-skip-permissions --model sonnet\n"},
		{name: "a saved conversation of the agent's folder", saved: "-home-agent-scratch", want: "--continue --dangerously-skip-permissions --model sonnet\n"},
		{name: "a saved conversation of another folder", saved: "-home-agent-scratch-repo", want: "--dangerously-skip-permissions --model sonnet\n"},
		{name: "no conversation", want: "--dangerously-skip-permissions --model sonnet\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			write(t, filepath.Join(bin, "claude"), "#!/bin/sh\necho \"$@\"\n")
			if tt.saved != "" {
				write(t, filepath.Join(home, ".claude", "projects", tt.saved, "1.jsonl"), "{}\n")
			}
			resume := Harness{}.Launch(ng.LaunchInput{Model: "sonnet", Dir: cmp.Or(tt.dir, "/home/agent/scratch")}).Resume
			env := command.Options{Env: map[string]string{"HOME": home, "PATH": bin + ":/usr/bin:/bin"}}

			got, err := command.Runner{}.RunWithOptions(t.Context(), env, resume[0], resume[1:]...)

			if err != nil {
				t.Fatalf("Resume failed: %v", got.Explain(err))
			}
			if got.Stdout != tt.want {
				t.Errorf("Resume ran claude with %q, want %q", got.Stdout, tt.want)
			}
		})
	}
}

func TestLaunch_FilesAnswerOnboardingTrustAndThePermissionWarningAndCarryThePrompt(t *testing.T) {
	launch := Harness{}.Launch(ng.LaunchInput{Prompt: "You are a worker.\n", Dir: "/home/agent/scratch"})

	if launch.Dir != "/home/agent/scratch" {
		t.Errorf("Dir = %q, want the folder that is trusted, /home/agent/scratch", launch.Dir)
	}
	var state struct {
		HasCompletedOnboarding bool
		Projects               map[string]struct{ HasTrustDialogAccepted bool }
	}
	read(t, launch, ".claude.json", &state)
	if !state.HasCompletedOnboarding || !state.Projects["/home/agent/scratch"].HasTrustDialogAccepted {
		t.Errorf(".claude.json = %+v, want onboarding done and /home/agent/scratch trusted", state)
	}
	var settings struct {
		SkipDangerousModePermissionPrompt bool
		Env                               map[string]string
	}
	read(t, launch, ".claude/settings.json", &settings)
	if !settings.SkipDangerousModePermissionPrompt || settings.Env["DISABLE_UPDATES"] != "1" || settings.Env["CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY"] != "1" || settings.Env["CLAUDE_CODE_TMUX_TRUECOLOR"] != "1" {
		t.Errorf("settings.json = %+v, want the permission warning skipped, updates and the feedback survey off, and full colour inside tmux", settings)
	}
	if got := harnesstest.File(t, launch, ".claude/CLAUDE.md"); got != "You are a worker.\n" {
		t.Errorf("CLAUDE.md = %q, want the kind's prompt", got)
	}
}

func TestLaunch_NamesTheHubsVariablesAndNeverWaitsToSearchForItsTools(t *testing.T) {
	want := `{"type": "http", "url": "http://${NG_HUB}", "headers": {"Authorization": "Bearer ${NG_HUB_TOKEN}"}, "alwaysLoad": true, "timeout": 3600000}`
	harnesstest.CheckHub(t, Harness{}, ".claude.json", want, "mcpServers", "ng-hub")
}

func TestLaunch_SessionStartHookWritesReady(t *testing.T) {
	var settings struct {
		Hooks struct {
			SessionStart []struct {
				Matcher string
				Hooks   []struct{ Type, Command string }
			}
		}
	}
	read(t, Harness{}.Launch(ng.LaunchInput{}), ".claude/settings.json", &settings)

	if got := settings.Hooks.SessionStart; len(got) == 1 && got[0].Matcher != "startup|resume" {
		t.Errorf("matcher = %q, want startup|resume, so a cleared or compacted conversation never says ready again", got[0].Matcher)
	}
	if len(settings.Hooks.SessionStart) != 1 || len(settings.Hooks.SessionStart[0].Hooks) != 1 {
		t.Fatalf("SessionStart = %+v, want one hook", settings.Hooks.SessionStart)
	}
	hook := settings.Hooks.SessionStart[0].Hooks[0]
	want := "mkdir -p /var/lib/ng && echo ready > /var/lib/ng/status.new && mv /var/lib/ng/status.new /var/lib/ng/status"
	if hook.Type != "command" || hook.Command != want {
		t.Errorf("hook = %+v, want the command %q", hook, want)
	}
}

func TestInstall_PinsAVersionAndItsChecksum(t *testing.T) {
	harnesstest.CheckInstall(t, Harness{}, "CLAUDE_CODE")
}

func read(t *testing.T, launch ng.Launch, path string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(harnesstest.File(t, launch, path)), into); err != nil {
		t.Fatalf("%s is not JSON: %v", path, err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil { //nolint:gosec // the stand-in harness must be executable
		t.Fatal(err)
	}
}
