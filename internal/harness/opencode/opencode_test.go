package opencode

import (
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
