package cli

import (
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessLs(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		config   *setuptest.Config
		keychain *setuptest.Keychain
		wantCode int
	}{
		{name: "a login per provider shows each state", args: []string{"harness", "ls"}, keychain: &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored", "fake.beta": "bad"}}, wantCode: exitOK},
		{name: "json gives each state", args: []string{"harness", "ls", "--json"}, keychain: &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored", "fake.beta": "bad"}}, wantCode: exitOK},
		{name: "a Keychain that does not answer gives the reason in JSON", args: []string{"harness", "ls", "--json"}, keychain: &setuptest.Keychain{Locked: true}, wantCode: exitOK},
		{name: "a harness ng does not support is listed", args: []string{"harness", "ls"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"gone", "fake"}}, wantCode: exitOK},
		{name: "a harness ng does not support is listed in JSON", args: []string{"harness", "ls", "--json"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"gone"}}, wantCode: exitOK},
		{name: "an unsupported ID that is not a harness ID is quoted", args: []string{"harness", "ls"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"x\tacme\tyes\nfake"}}, wantCode: exitOK},
		{name: "the default harness is marked", args: []string{"harness", "ls"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"gone", "fake"}, DefaultHarness: "fake"}, wantCode: exitOK},
		{name: "the default harness is marked in JSON", args: []string{"harness", "ls", "--json"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"gone", "fake"}, DefaultHarness: "fake"}, wantCode: exitOK},
		{name: "no harness added names ng harness add", args: []string{"harness", "ls"}, config: &setuptest.Config{Exists: true}, wantCode: exitOK},
		{name: "no harness added as JSON is an empty list", args: []string{"harness", "ls", "--json"}, config: &setuptest.Config{Exists: true}, wantCode: exitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := tt.config
			if config == nil {
				config = &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
			}
			keychain := tt.keychain
			if keychain == nil {
				keychain = &setuptest.Keychain{}
			}
			stdout, stderr, code := runNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{ProviderIDs: []string{"acme", "beta", "gamma"}}}}, tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
