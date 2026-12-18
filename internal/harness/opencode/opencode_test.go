package opencode

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestProviders_TakeEachProvidersAPIKey(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		value    string
		ok       bool
	}{
		{name: "an Anthropic API key", provider: "anthropic", value: "sk-ant-api03-AbC_dEf-123", ok: true},
		{name: "a subscription token given for Anthropic", provider: "anthropic", value: "sk-ant-oat01-AbC"},
		{name: "an OpenAI project key", provider: "openai", value: "sk-proj-AbC_dEf-123", ok: true},
		{name: "an Anthropic key given for OpenAI", provider: "openai", value: "sk-ant-api03-AbC"},
		{name: "an xAI key", provider: "xai", value: "xai-AbC123", ok: true},
		{name: "an OpenAI key given for xAI", provider: "xai", value: "sk-AbC123"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := find(t, tt.provider).Check(ng.NewSecret(tt.value))

			if (err == nil) != tt.ok {
				t.Errorf("Check(%s, %q) = %v, want ok %t", tt.provider, tt.value, err, tt.ok)
			}
		})
	}
}

func TestProviders_DirectionsNameTheConsoleAndHowTheKeyStarts(t *testing.T) {
	consoles := map[string]string{
		"anthropic": "https://console.anthropic.com/settings/keys",
		"openai":    "https://platform.openai.com/api-keys",
		"xai":       "https://console.x.ai",
	}
	for _, p := range (Harness{}).Providers() {
		t.Run(p.ID, func(t *testing.T) {
			if !strings.Contains(p.Directions, consoles[p.ID]) || !strings.Contains(p.Directions, "starts with "+p.Prefix+".") {
				t.Errorf("Directions = %q, want it to name %s and say the key starts with %s", p.Directions, consoles[p.ID], p.Prefix)
			}
		})
	}
}

func TestNames_NeverChange(t *testing.T) {
	if got := (Harness{}).ID(); got != "opencode" {
		t.Errorf("ID() = %q, want opencode, the name config.toml and the Keychain already hold", got)
	}
	if got, want := ng.ProviderIDs(Harness{}), []string{"anthropic", "openai", "xai"}; !slices.Equal(got, want) {
		t.Errorf("providers = %v, want %v, the names the Keychain already holds", got, want)
	}
}

func find(t *testing.T, id string) ng.Provider {
	t.Helper()
	provider, found := ng.FindProvider(Harness{}, id)
	if !found {
		t.Fatalf("OpenCode has no provider %q", id)
	}
	return provider
}

func TestProviders_EachKeyTravelsInItsProvidersVariable(t *testing.T) {
	want := map[string]string{"anthropic": "ANTHROPIC_API_KEY", "openai": "OPENAI_API_KEY", "xai": "XAI_API_KEY"}
	for id, env := range want {
		if got := find(t, id).Env; got != env {
			t.Errorf("%s Env = %q, want %q", id, got, env)
		}
	}
}

func TestLaunch_CommandsApproveEverythingAndResumeContinues(t *testing.T) {
	launch := Harness{}.Launch(ng.LaunchInput{Model: "openai/gpt-5"})

	if want := []string{"opencode", "--standalone", "--auto"}; !slices.Equal(launch.Start, want) {
		t.Errorf("Start = %q, want %q", launch.Start, want)
	}
	if want := []string{"opencode", "--standalone", "--auto", "--continue"}; !slices.Equal(launch.Resume, want) {
		t.Errorf("Resume = %q, want %q", launch.Resume, want)
	}
}

func TestLaunch_ConfigNamesTheModelOnlyWhenThereIsOne(t *testing.T) {
	tests := []struct {
		name  string
		model string
		want  map[string]string
	}{
		{name: "a model", model: "openai/gpt-5", want: map[string]string{"update": "disable", "model": "openai/gpt-5"}},
		{name: "no model", want: map[string]string{"update": "disable"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			launch := Harness{}.Launch(ng.LaunchInput{Model: tt.model})

			var got map[string]string
			if err := json.Unmarshal([]byte(file(t, launch, ".config/opencode/opencode.json")), &got); err != nil {
				t.Fatalf("opencode.json is not JSON: %v", err)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("opencode.json = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLaunch_FilesCarryThePromptAndThePluginThatWritesReady(t *testing.T) {
	launch := Harness{}.Launch(ng.LaunchInput{Prompt: "You are a worker.\n"})

	if got := file(t, launch, ".config/opencode/AGENTS.md"); got != "You are a worker.\n" {
		t.Errorf("AGENTS.md = %q, want the kind's prompt", got)
	}
	plugin := file(t, launch, ".config/opencode/plugins/ng-ready.js")
	if !strings.Contains(plugin, `"`+string(ng.HarnessReady)+`\n"`) || !strings.Contains(plugin, `"`+ng.StatusFile+`")`) {
		t.Errorf("the plugin does not write %s to %s:\n%s", ng.HarnessReady, ng.StatusFile, plugin)
	}
}

func TestInstall_PinsAVersionAndItsChecksum(t *testing.T) {
	install := Harness{}.Install()

	for _, pin := range []string{`(?m)^ARG OPENCODE_VERSION=[0-9]+\.[0-9]+\.[0-9]+$`, `(?m)^ARG OPENCODE_SHA256=[0-9a-f]{64}$`, `sha256sum -c`} {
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
