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

func TestRun_HarnessLogin(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "harness with no subcommand prints its help", args: []string{"harness"}, wantCode: exitOK},
		{name: "no terminal asks nothing and exits 2", args: []string{"harness", "login", "fake"}, wantCode: exitCheckFoundWork},
		{name: "a harness that is not added is misuse", args: []string{"harness", "login", "other"}, wantCode: exitError},
		{name: "a third argument is misuse", args: []string{"harness", "login", "fake", "acme", "extra"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			keychain := loggedIn()
			app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{
				Config:    &setuptest.Config{Exists: true, Harnesses: []string{"fake"}},
				Keychain:  keychain,
				Harnesses: []ng.Harness{fakeHarness{}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if want := loggedIn().Stored; !maps.Equal(keychain.Stored, want) {
				t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// startHarnessLogin runs ng harness login on a terminal, for a harness with the providers acme and zeta and an old login to each.
func startHarnessLogin(t *testing.T, args ...string) (prompt, *setuptest.Keychain, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-old", "fake.zeta": "tok-old"}}
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Setup: setup.Setup{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"fake"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "zeta"}}},
	}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), append([]string{"harness", "login"}, args...)) }()
	return prompt{keyboard: keyboard, terminal: terminal}, keychain, code
}

func TestRun_HarnessLoginOnATerminalAsksForTheProviderThenReplacesItsLogin(t *testing.T) {
	p, keychain, code := startHarnessLogin(t, "fake")

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-the-code\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the login to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := map[string]string{"fake.acme": "tok-old", "fake.zeta": "tok-the-code"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	if strings.Contains(screen, "tok-the-code") {
		t.Error("the screen showed the token")
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessLoginTokenOfTheWrongShapeSaysWhyAndAsksAgain(t *testing.T) {
	p, keychain, code := startHarnessLogin(t, "fake", "acme")

	screen := p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "junk\r")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-good\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the login to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if keychain.Stored["fake.acme"] != "tok-good" {
		t.Errorf("the Keychain holds %v, want only the good token stored", keychain.Stored)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessLoginPasteOfSeveralLinesSaysWhyAndAsksAgain(t *testing.T) {
	p, keychain, code := startHarnessLogin(t, "fake", "acme")

	screen := p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "\x1b[200~tok-\rgood\r\x1b[201~")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-good\r")
	screen += p.readUntil(t, "Keychain.\r\n")

	if got := within(t, "the login to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if keychain.Stored["fake.acme"] != "tok-good" {
		t.Errorf("the Keychain holds %v, want only the one-line token stored", keychain.Stored)
	}
	if !strings.Contains(screen, "the paste held more than one line: copy the token as one line") {
		t.Errorf("screen = %q, want it to say why the paste was refused", screen)
	}
}

func TestRun_HarnessLoginCtrlCAtTheTokenKeepsTheOldLogin(t *testing.T) {
	p, _, code := startHarnessLogin(t, "fake", "acme")
	p.readUntil(t, tokenPrompt)

	p.typeKeys(t, "\x03")

	if got := within(t, "the login to end", func() int { return <-code }); got != exitCancelled {
		t.Errorf("exit code = %d, want %d", got, exitCancelled)
	}
}
