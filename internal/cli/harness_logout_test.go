package cli

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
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
		{name: "a harness that is not added is misuse", args: []string{"harness", "logout", "other", "--yes"}, wantCode: exitError, wantStored: map[string]string{"fake.acme": "tok-stored"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			keychain := loggedIn()
			if tt.stored != nil {
				keychain.stored = tt.stored
			}
			config := &fakeConfig{exists: true, harnesses: []string{"fake"}}
			app := App{Stdout: &stdout, Stderr: &stderr, Logout: setup.Logout{
				Config:    config,
				Keychain:  keychain,
				Harnesses: []ng.Harness{fakeHarness{}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !maps.Equal(keychain.stored, tt.wantStored) {
				t.Errorf("the Keychain holds %v, want %v", keychain.stored, tt.wantStored)
			}
			if len(config.harnesses) != 1 {
				t.Errorf("harnesses = %v, want fake still added", config.harnesses)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// startHarnessLogout runs ng harness logout on a terminal, for a harness with the providers acme and zeta and a login to each.
func startHarnessLogout(t *testing.T, args ...string) (prompt, *fakeKeychain, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	keychain := &fakeKeychain{stored: map[string]string{"fake.acme": "tok-stored", "fake.zeta": "tok-stored"}}
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Logout: setup.Logout{
		Config:    &fakeConfig{exists: true, harnesses: []string{"fake"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "zeta"}}},
	}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), append([]string{"harness", "logout"}, args...)) }()
	return prompt{keyboard: keyboard, terminal: terminal}, keychain, code
}

func TestRun_HarnessLogoutOnATerminalAsksForTheProviderThenConfirms(t *testing.T) {
	p, keychain, code := startHarnessLogout(t, "fake")

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the logout to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := map[string]string{"fake.acme": "tok-stored"}; !maps.Equal(keychain.stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.stored, want)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessLogoutAnswerOtherThanYesRemovesNothing(t *testing.T) {
	for _, answer := range []string{"", "n", "maybe"} {
		t.Run("answer "+answer, func(t *testing.T) {
			p, keychain, code := startHarnessLogout(t, "fake", "acme")
			p.readUntil(t, "[y/N] ")

			p.typeKeys(t, answer+"\r")
			p.readUntil(t, "Nothing removed.\r\n")

			if got := within(t, "the logout to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			if len(keychain.stored) != 2 {
				t.Errorf("the Keychain holds %v, want both logins", keychain.stored)
			}
		})
	}
}

func TestRun_HarnessLogoutCtrlCAtTheQuestionRemovesNothing(t *testing.T) {
	p, keychain, code := startHarnessLogout(t, "fake", "acme")
	p.readUntil(t, "[y/N] ")

	p.typeKeys(t, "\x03")

	if got := within(t, "the logout to end", func() int { return <-code }); got != exitCancelled {
		t.Errorf("exit code = %d, want %d", got, exitCancelled)
	}
	if len(keychain.stored) != 2 {
		t.Errorf("the Keychain holds %v, want both logins", keychain.stored)
	}
}

func TestRun_HarnessLogoutFailurePartWayPrintsWhatWasRemoved(t *testing.T) {
	var stdout, stderr bytes.Buffer
	keychain := &fakeKeychain{stored: map[string]string{"fake.acme": "tok-stored", "fake.zeta": "tok-stored"}, failDelete: "fake.zeta"}
	app := App{Stdout: &stdout, Stderr: &stderr, Logout: setup.Logout{
		Config:    &fakeConfig{exists: true, harnesses: []string{"fake"}},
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
