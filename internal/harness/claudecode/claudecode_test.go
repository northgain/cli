package claudecode

import (
	"strings"
	"testing"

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
