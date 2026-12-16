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
