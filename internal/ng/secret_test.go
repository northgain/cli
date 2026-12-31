package ng

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSecret_RevealReturnsTheValue(t *testing.T) {
	tests := []struct {
		name   string
		secret Secret
		want   string
	}{
		{name: "a secret holds its value", secret: NewSecret("hunter2"), want: "hunter2"},
		{name: "the zero secret is empty", secret: Secret{}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.secret.Reveal(); got != tt.want {
				t.Errorf("Reveal() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSecret_NoFormatPrintsTheValue(t *testing.T) {
	secret := NewSecret("hunter2")
	type holder struct {
		Exported Secret
		hidden   Secret
	}
	held := holder{Exported: secret, hidden: secret}
	encoded, err := json.Marshal(held)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	tests := []struct {
		name    string
		printed string
	}{
		{name: "%v", printed: fmt.Sprintf("%v", secret)},
		{name: "%+v", printed: fmt.Sprintf("%+v", secret)},
		{name: "%#v", printed: fmt.Sprintf("%#v", secret)},
		{name: "%q", printed: fmt.Sprintf("%q", secret)},
		{name: "a pointer to it", printed: fmt.Sprintf("%v", &secret)},
		{name: "%v of a struct that holds it", printed: fmt.Sprintf("%v", held)},
		{name: "%+v of a struct that holds it", printed: fmt.Sprintf("%+v", held)},
		{name: "%#v of a struct that holds it", printed: fmt.Sprintf("%#v", held)},
		{name: "JSON", printed: string(encoded)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if strings.Contains(tt.printed, "hunter2") {
				t.Errorf("printed %q, which holds the value", tt.printed)
			}
		})
	}
}

func TestSecret_StringIsAPlaceholder(t *testing.T) {
	if got := NewSecret("hunter2").String(); got != "[redacted]" {
		t.Errorf("String() = %q, want %q", got, "[redacted]")
	}
}

func TestRedact_ReplacesEachSecretAndDropsControlCharacters(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		secrets []string
		want    string
	}{
		{name: "a token", text: "GH_TOKEN=ghp_abc123 git push", secrets: []string{"ghp_abc123"}, want: "GH_TOKEN=[redacted] git push"},
		{name: "a token twice", text: "ghp_abc ghp_abc", secrets: []string{"ghp_abc"}, want: "[redacted] [redacted]"},
		{name: "a token split by a control character", text: "ghp_\x1babc", secrets: []string{"ghp_abc"}, want: "[redacted]"},
		{name: "a token that holds another", text: "sk-ant-oat01-abc", secrets: []string{"abc", "sk-ant-oat01-abc"}, want: "[redacted]"},
		{name: "an empty secret", text: "words", secrets: []string{""}, want: "words"},
		{name: "control characters, no secrets", text: "\x1b[31mred\x1b[0m\tand\n", want: "[31mred[0m\tand\n"},
		{name: "a long token split across two lines", text: "gho_0123456789abcdefgh\nijklmnopqrstuvwxyz0123", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "[redacted]\n[redacted]"},
		{name: "the start of a long token cut short", text: "url https://x:gho_0123456789ab", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "url https://x:[redacted]"},
		{name: "fewer characters of a token than a piece are left", text: "ends gho_0123", secrets: []string{"gho_0123456789abcdefghijklmnopqrstuvwxyz0123"}, want: "ends gho_0123"},
		{name: "a short token whole", text: "pin 1234", secrets: []string{"1234"}, want: "pin [redacted]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			secrets := make([]Secret, 0, len(tt.secrets))
			for _, value := range tt.secrets {
				secrets = append(secrets, NewSecret(value))
			}

			if got := Redact(tt.text, secrets); got != tt.want {
				t.Errorf("Redact(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func secretsOf(values []string) []Secret {
	secrets := make([]Secret, 0, len(values))
	for _, value := range values {
		secrets = append(secrets, NewSecret(value))
	}
	return secrets
}
