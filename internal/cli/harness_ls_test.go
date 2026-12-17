package cli

import (
	"bytes"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

func TestRun_HarnessLs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		config   *fakeConfig
		keychain *fakeKeychain
		wantCode int
	}{
		{name: "a login per provider shows each state", args: []string{"harness", "ls"}, keychain: &fakeKeychain{stored: map[string]string{"fake.acme": "tok-stored", "fake.beta": "bad"}}, wantCode: exitOK},
		{name: "json gives each state", args: []string{"harness", "ls", "--json"}, keychain: &fakeKeychain{stored: map[string]string{"fake.acme": "tok-stored", "fake.beta": "bad"}}, wantCode: exitOK},
		{name: "a Keychain that does not answer shows unknown", args: []string{"harness", "ls"}, keychain: &fakeKeychain{getErr: true}, wantCode: exitOK},
		{name: "a Keychain that does not answer gives the reason in JSON", args: []string{"harness", "ls", "--json"}, keychain: &fakeKeychain{getErr: true}, wantCode: exitOK},
		{name: "a harness ng does not support is listed", args: []string{"harness", "ls"}, config: &fakeConfig{exists: true, harnesses: []string{"gone", "fake"}}, wantCode: exitOK},
		{name: "a harness ng does not support is listed in JSON", args: []string{"harness", "ls", "--json"}, config: &fakeConfig{exists: true, harnesses: []string{"gone"}}, wantCode: exitOK},
		{name: "an unsupported ID that is not a harness ID is quoted", args: []string{"harness", "ls"}, config: &fakeConfig{exists: true, harnesses: []string{"x\tacme\tyes\nfake"}}, wantCode: exitOK},
		{name: "no harness added names ng harness add", args: []string{"harness", "ls"}, config: &fakeConfig{exists: true}, wantCode: exitOK},
		{name: "no harness added as JSON is an empty list", args: []string{"harness", "ls", "--json"}, config: &fakeConfig{exists: true}, wantCode: exitOK},
		{name: "no config file says to run ng setup", args: []string{"harness", "ls"}, config: &fakeConfig{}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := tt.config
			if config == nil {
				config = &fakeConfig{exists: true, harnesses: []string{"fake"}}
			}
			keychain := tt.keychain
			if keychain == nil {
				keychain = &fakeKeychain{}
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{
				Config:    config,
				Keychain:  keychain,
				Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "beta", "gamma"}}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
