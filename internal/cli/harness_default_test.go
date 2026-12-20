package cli

import (
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessDefault(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		setErr      error
		wantCode    int
		wantDefault string
	}{
		{name: "an added harness becomes the default", args: []string{"harness", "default", "other"}, wantCode: exitOK, wantDefault: "other"},
		{name: "json says it changed", args: []string{"harness", "default", "other", "--json"}, wantCode: exitOK, wantDefault: "other"},
		{name: "the default already says so", args: []string{"harness", "default", "fake"}, wantCode: exitOK, wantDefault: "fake"},
		{name: "the default already as JSON says nothing changed", args: []string{"harness", "default", "fake", "--json"}, wantCode: exitOK, wantDefault: "fake"},
		{name: "a harness that is not added is misuse", args: []string{"harness", "default", "third"}, wantCode: exitError, wantDefault: "fake"},
		{name: "no harness named is misuse", args: []string{"harness", "default"}, wantCode: exitError, wantDefault: "fake"},
		{name: "a second argument is misuse", args: []string{"harness", "default", "other", "extra"}, wantCode: exitError, wantDefault: "fake"},
		{
			name:        "a config file one line cannot change fails and names the line",
			args:        []string{"harness", "default", "other"},
			setErr:      errors.New(`config.toml: ng could not set the default harness by changing one line; set this line above the first table: default_harness = "other"`),
			wantCode:    exitError,
			wantDefault: "fake",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &setuptest.Config{Exists: true, Harnesses: []string{"fake", "other"}, DefaultHarness: "fake", SetDefaultErr: tt.setErr}
			harnesses := []ng.Harness{ngtest.Harness{}, ngtest.Harness{HarnessID: "other"}, ngtest.Harness{HarnessID: "third"}}

			stdout, stderr, code := runNg(t, setup.Machine{Config: config, Keychain: &setuptest.Keychain{}, Harnesses: harnesses}, tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if config.DefaultHarness != tt.wantDefault {
				t.Errorf("default harness = %q, want %q", config.DefaultHarness, tt.wantDefault)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
