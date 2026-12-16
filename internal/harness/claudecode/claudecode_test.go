package claudecode

import (
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestCheckCredential(t *testing.T) {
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
		{name: "nothing", value: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Harness{}.CheckCredential("anthropic", ng.NewSecret(tt.value))

			if (err == nil) != tt.ok {
				t.Errorf("CheckCredential(%q) = %v, want ok %t", tt.value, err, tt.ok)
			}
			if err != nil && tt.value != "" && strings.Contains(err.Error(), tt.value) {
				t.Errorf("error %q repeats the credential", err)
			}
		})
	}
}

func TestProviderOtherThanAnthropicIsRefused(t *testing.T) {
	_, directionsErr := Harness{}.Directions("openai")
	checkErr := Harness{}.CheckCredential("openai", ng.NewSecret("sk-ant-oat01-AbC"))

	for _, err := range []error{directionsErr, checkErr} {
		if err == nil || !strings.Contains(err.Error(), `Claude Code has no provider "openai", only anthropic`) {
			t.Errorf("error = %v, want it to name the one provider", err)
		}
	}
}

func TestDirections_NameSetupToken(t *testing.T) {
	got, err := Harness{}.Directions("anthropic")
	if err != nil {
		t.Fatalf("Directions: %v", err)
	}
	if !strings.Contains(got, "claude setup-token") {
		t.Errorf("Directions = %q, want it to name claude setup-token", got)
	}
}
