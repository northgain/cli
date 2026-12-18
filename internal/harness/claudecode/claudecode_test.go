package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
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

func TestLaunch_ResumeContinuesOnlyASavedConversation(t *testing.T) {
	tests := []struct {
		name  string
		saved bool
		want  string
	}{
		{name: "a saved conversation", saved: true, want: "--continue --dangerously-skip-permissions --model sonnet\n"},
		{name: "no conversation", want: "--dangerously-skip-permissions --model sonnet\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			write(t, filepath.Join(bin, "claude"), "#!/bin/sh\necho \"$@\"\n")
			if tt.saved {
				write(t, filepath.Join(home, ".claude", "projects", "-home-agent-scratch", "1.jsonl"), "{}\n")
			}
			resume := Harness{}.Launch(ng.LaunchInput{Model: "sonnet"}).Resume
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

func TestLaunch_FilesSkipEveryFirstRunScreenAndCarryThePrompt(t *testing.T) {
	launch := Harness{}.Launch(ng.LaunchInput{Prompt: "You are a worker.\n", Dir: "/home/agent/scratch"})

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
	if !settings.SkipDangerousModePermissionPrompt || settings.Env["DISABLE_UPDATES"] != "1" {
		t.Errorf("settings.json = %+v, want the permission warning skipped and updates off", settings)
	}
	if got := file(t, launch, ".claude/CLAUDE.md"); got != "You are a worker.\n" {
		t.Errorf("CLAUDE.md = %q, want the kind's prompt", got)
	}
}

func TestLaunch_SessionStartHookWritesReady(t *testing.T) {
	var settings struct {
		Hooks struct {
			SessionStart []struct {
				Hooks []struct{ Type, Command string }
			}
		}
	}
	read(t, Harness{}.Launch(ng.LaunchInput{}), ".claude/settings.json", &settings)

	if len(settings.Hooks.SessionStart) != 1 || len(settings.Hooks.SessionStart[0].Hooks) != 1 {
		t.Fatalf("SessionStart = %+v, want one hook", settings.Hooks.SessionStart)
	}
	hook := settings.Hooks.SessionStart[0].Hooks[0]
	if hook.Type != "command" || !strings.Contains(hook.Command, "echo "+string(ng.HarnessReady)+" >") || !strings.HasSuffix(hook.Command, " "+ng.StatusFile) {
		t.Errorf("hook = %+v, want a command that writes %s to %s", hook, ng.HarnessReady, ng.StatusFile)
	}
}

func TestInstall_PinsAVersionAndItsChecksum(t *testing.T) {
	install := Harness{}.Install()

	for _, pin := range []string{`(?m)^ARG CLAUDE_CODE_VERSION=[0-9]+\.[0-9]+\.[0-9]+$`, `(?m)^ARG CLAUDE_CODE_SHA256=[0-9a-f]{64}$`, `sha256sum -c`} {
		if !regexp.MustCompile(pin).MatchString(install) {
			t.Errorf("Install() does not match %s:\n%s", pin, install)
		}
	}
	if regexp.MustCompile(`\|\s*(ba)?sh\b`).MatchString(install) {
		t.Errorf("Install() pipes a download into a shell:\n%s", install)
	}
}

func file(t *testing.T, launch ng.Launch, path string) string {
	t.Helper()
	for _, f := range launch.Files {
		if f.Path == path {
			return f.Content
		}
	}
	t.Fatalf("Launch has no file %s", path)
	return ""
}

func read(t *testing.T, launch ng.Launch, path string, into any) {
	t.Helper()
	if err := json.Unmarshal([]byte(file(t, launch, path)), into); err != nil {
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
