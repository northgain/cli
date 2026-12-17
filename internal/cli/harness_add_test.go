package cli

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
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
		{name: "an added harness with a login says it is added", args: []string{"harness", "add", "fake"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}, stored: loggedIn().Stored, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "an added harness with no login names the login", args: []string{"harness", "add", "fake"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "an added harness as JSON says it was not added", args: []string{"harness", "add", "fake", "--json"}, config: &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}, stored: loggedIn().Stored, wantCode: exitOK, wantHarnesses: []string{"fake"}},
		{name: "a Keychain that does not answer names no login", args: []string{"harness", "add", "fake"}, getErr: true, wantCode: exitError, wantHarnesses: []string{"fake"}},
		{name: "a Keychain that does not answer leaves logged_in out of JSON", args: []string{"harness", "add", "fake", "--json"}, getErr: true, wantCode: exitError, wantHarnesses: []string{"fake"}},
		{name: "a harness ng does not support is misuse", args: []string{"harness", "add", "other"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := tt.config
			if config == nil {
				config = &setuptest.Config{Exists: true}
			}
			keychain := &setuptest.Keychain{Stored: map[string]string{}, Locked: tt.getErr}
			if tt.stored != nil {
				keychain.Stored = maps.Clone(tt.stored)
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{Config: config, Keychain: keychain, Harnesses: []ng.Harness{fakeHarness{}}}}

			code := app.Run(t.Context(), tt.args)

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

// startHarnessAdd runs ng harness add fake on a terminal, for a harness with the one provider acme, no login and nothing added.
func startHarnessAdd(t *testing.T) (prompt, *setuptest.Config, *setuptest.Keychain, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	config := &setuptest.Config{Exists: true}
	keychain := &setuptest.Keychain{Stored: map[string]string{}}
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Setup: setup.Setup{Config: config, Keychain: keychain, Harnesses: []ng.Harness{fakeHarness{}}}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), []string{"harness", "add", "fake"}) }()
	return prompt{keyboard: keyboard, terminal: terminal}, config, keychain, code
}

func TestRun_HarnessAddOnATerminalOffersTheLoginThenSavesIt(t *testing.T) {
	p, config, keychain, code := startHarnessAdd(t)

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
			p, config, keychain, code := startHarnessAdd(t)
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
