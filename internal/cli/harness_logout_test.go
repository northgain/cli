package cli

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessLogout(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		stored     map[string]string
		wantCode   int
		wantStored map[string]string
	}{
		{name: "no terminal and no yes asks nothing and exits 2", args: []string{"harness", "logout", "fake"}, wantCode: exitCheckFoundWork, wantStored: map[string]string{"fake.acme": "tok-stored"}},
		{name: "json without yes asks nothing and exits 2", args: []string{"harness", "logout", "fake", "--json"}, wantCode: exitCheckFoundWork, wantStored: map[string]string{"fake.acme": "tok-stored"}},
		{name: "yes removes the login", args: []string{"harness", "logout", "fake", "--yes"}, wantCode: exitOK, wantStored: map[string]string{}},
		{name: "yes as JSON says what it removed", args: []string{"harness", "logout", "fake", "--yes", "--json"}, wantCode: exitOK, wantStored: map[string]string{}},
		{name: "a login already gone says so", args: []string{"harness", "logout", "fake", "acme", "--yes"}, stored: map[string]string{}, wantCode: exitOK, wantStored: map[string]string{}},
		{name: "a login already gone as JSON says so", args: []string{"harness", "logout", "fake", "--yes", "--json"}, stored: map[string]string{}, wantCode: exitOK, wantStored: map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			keychain := loggedIn()
			if tt.stored != nil {
				keychain.Stored = tt.stored
			}
			config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
			app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{
				Config:    config,
				Keychain:  keychain,
				Harnesses: []ng.Harness{fakeHarness{}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !maps.Equal(keychain.Stored, tt.wantStored) {
				t.Errorf("the Keychain holds %v, want %v", keychain.Stored, tt.wantStored)
			}
			if len(config.Harnesses) != 1 {
				t.Errorf("harnesses = %v, want fake still added", config.Harnesses)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_HarnessLogoutOnATerminalAsksForTheProviderThenConfirms(t *testing.T) {
	m, keychain, _ := twoLogins()
	p, code := startNg(t, m, "harness", "logout", "fake")

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the logout to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := map[string]string{"fake.acme": "tok-old"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessLogoutAnswerOtherThanYesRemovesNothing(t *testing.T) {
	for _, answer := range []string{"", "n", "maybe"} {
		t.Run("answer "+answer, func(t *testing.T) {
			m, keychain, _ := twoLogins()
			p, code := startNg(t, m, "harness", "logout", "fake", "acme")
			p.readUntil(t, "[y/N] ")

			p.typeKeys(t, answer+"\r")
			p.readUntil(t, "Nothing removed.\r\n")

			if got := within(t, "the logout to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			if len(keychain.Stored) != 2 {
				t.Errorf("the Keychain holds %v, want both logins", keychain.Stored)
			}
		})
	}
}

func TestRun_HarnessLogoutCtrlCAtTheQuestionRemovesNothing(t *testing.T) {
	m, keychain, _ := twoLogins()
	p, code := startNg(t, m, "harness", "logout", "fake", "acme")
	p.readUntil(t, "[y/N] ")

	p.typeKeys(t, "\x03")

	if got := within(t, "the logout to end", func() int { return <-code }); got != exitCancelled {
		t.Errorf("exit code = %d, want %d", got, exitCancelled)
	}
	if len(keychain.Stored) != 2 {
		t.Errorf("the Keychain holds %v, want both logins", keychain.Stored)
	}
}

func TestRun_HarnessLogoutFailurePartWayPrintsWhatWasRemoved(t *testing.T) {
	var stdout, stderr bytes.Buffer
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored", "fake.zeta": "tok-stored"}, FailDelete: "fake.zeta"}
	app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"fake"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "zeta"}}},
	}}

	code := app.Run(t.Context(), []string{"harness", "logout", "fake", "--yes"})

	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	golden(t, "stdout", stdout.Bytes())
	golden(t, "stderr", stderr.Bytes())
}
