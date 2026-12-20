package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessAdd(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		config        *setuptest.Config
		stored        map[string]string
		getErr        bool
		wantCode      int
		wantHarnesses []string
	}{
		{name: "no terminal adds and names the login", args: []string{"harness", "add", "fake"}, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "json adds and asks nothing", args: []string{"harness", "add", "fake", "--json"}, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "an added harness with a login says it is added", args: []string{"harness", "add", "fake"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, stored: loggedIn().Stored, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "an added harness with no login names the login", args: []string{"harness", "add", "fake"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "an added harness as JSON says it was not added", args: []string{"harness", "add", "fake", "--json"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}, stored: loggedIn().Stored, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "a Keychain that does not answer names no login", args: []string{"harness", "add", "fake"}, getErr: true, wantCode: exitError, wantHarnesses: []string{"fake"}},
		{name: "a Keychain that does not answer says the login is unknown in JSON", args: []string{"harness", "add", "fake", "--json"}, getErr: true, wantCode: exitError, wantHarnesses: []string{"fake"}},
		{name: "a harness ng does not support is misuse", args: []string{"harness", "add", "other"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := tt.config
			if config == nil {
				config = &setuptest.Config{Exists: true}
			}
			keychain := &setuptest.Keychain{Stored: map[string]string{}, Locked: tt.getErr}
			if tt.stored != nil {
				keychain.Stored = maps.Clone(tt.stored)
			}
			stdout, stderr, code := runNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{}}}, tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !slices.Equal(config.Harnesses, tt.wantHarnesses) {
				t.Errorf("harnesses = %v, want %v", config.Harnesses, tt.wantHarnesses)
			}
			if want := tt.stored; len(keychain.Stored) != len(want) {
				t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_HarnessAddOnATerminalOffersTheLoginThenSavesIt(t *testing.T) {
	config, keychain := &setuptest.Config{Exists: true}, &setuptest.Keychain{}
	p, code := startNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{}}}, "harness", "add", "fake")

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "1\r")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-the-code\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the add to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := map[string]string{"fake.acme": "tok-the-code"}; !maps.Equal(keychain.Stored, want) || !slices.Equal(config.Harnesses, []string{"fake"}) {
		t.Errorf("the Keychain holds %v and harnesses = %v, want the login saved and fake added", keychain.Stored, config.Harnesses)
	}
	if strings.Contains(screen, "tok-the-code") {
		t.Error("the screen showed the token")
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessAddSkippingOrCancellingTheLoginKeepsTheHarnessAdded(t *testing.T) {
	tests := []struct {
		name     string
		keys     string
		wantCode int
	}{
		{name: "skip", keys: "2\r", wantCode: exitOK},
		{name: "ctrl-c", keys: "\x03", wantCode: exitCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, keychain := &setuptest.Config{Exists: true}, &setuptest.Keychain{}
			p, code := startNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{}}}, "harness", "add", "fake")
			p.readUntil(t, "  > ")

			p.typeKeys(t, tt.keys)
			p.readUntil(t, "Not logged in yet: run ng harness login fake\r\n")

			if got := within(t, "the add to end", func() int { return <-code }); got != tt.wantCode {
				t.Errorf("exit code = %d, want %d", got, tt.wantCode)
			}
			if len(keychain.Stored) != 0 || !slices.Equal(config.Harnesses, []string{"fake"}) {
				t.Errorf("the Keychain holds %v and harnesses = %v, want no login and fake added", keychain.Stored, config.Harnesses)
			}
		})
	}
}
