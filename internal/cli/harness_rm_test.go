package cli

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessRm(t *testing.T) {
	added := []string{"fake", "codex"}
	tests := []struct {
		name          string
		args          []string
		removeErr     error
		wantCode      int
		wantStored    map[string]string
		wantHarnesses []string
	}{
		{name: "no terminal and no yes asks nothing and exits 2", args: []string{"harness", "rm", "fake"}, wantCode: exitCheckFoundWork, wantStored: map[string]string{"fake.acme": "tok-stored"}, wantHarnesses: added},
		{name: "json without yes asks nothing and exits 2", args: []string{"harness", "rm", "fake", "--json"}, wantCode: exitCheckFoundWork, wantStored: map[string]string{"fake.acme": "tok-stored"}, wantHarnesses: added},
		{name: "yes logs out and takes the harness out", args: []string{"harness", "rm", "fake", "--yes"}, wantCode: exitOK, wantStored: map[string]string{}, wantHarnesses: []string{"codex"}},
		{name: "yes as JSON says what it removed", args: []string{"harness", "rm", "fake", "--yes", "--json"}, wantCode: exitOK, wantStored: map[string]string{}, wantHarnesses: []string{"codex"}},
		{name: "a name ng does not support is taken out", args: []string{"harness", "rm", "codex", "--yes"}, wantCode: exitOK, wantStored: map[string]string{"fake.acme": "tok-stored"}, wantHarnesses: []string{"fake"}},
		{name: "a harness that is not added is misuse", args: []string{"harness", "rm", "other", "--yes"}, wantCode: exitError, wantStored: map[string]string{"fake.acme": "tok-stored"}, wantHarnesses: added},
		{
			name:          "a config file one line cannot change still reports the logins removed",
			args:          []string{"harness", "rm", "fake", "--yes"},
			removeErr:     errors.New(`config.toml: ng could not remove the harness by changing one line; set this line above the first table: harnesses = ["codex"]`),
			wantCode:      exitError,
			wantStored:    map[string]string{},
			wantHarnesses: added,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			keychain := loggedIn()
			config := &setuptest.Config{Exists: true, Harnesses: slices.Clone(added), RemoveErr: tt.removeErr}
			app := App{Stdout: &stdout, Stderr: &stderr, Setup: setup.Setup{Config: config, Keychain: keychain, Harnesses: []ng.Harness{fakeHarness{}}}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !maps.Equal(keychain.Stored, tt.wantStored) || !slices.Equal(config.Harnesses, tt.wantHarnesses) {
				t.Errorf("the Keychain holds %v and harnesses = %v, want %v and %v", keychain.Stored, config.Harnesses, tt.wantStored, tt.wantHarnesses)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// startHarnessRm runs ng harness rm on a terminal, with fake, which has the providers acme and zeta and a login to each, as the only harness.
func startHarnessRm(t *testing.T, args ...string) (prompt, *setuptest.Keychain, *setuptest.Config, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored", "fake.zeta": "tok-stored"}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Setup: setup.Setup{
		Config:    config,
		Keychain:  keychain,
		Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "zeta"}}},
	}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), append([]string{"harness", "rm"}, args...)) }()
	return prompt{keyboard: keyboard, terminal: terminal}, keychain, config, code
}

func TestRun_HarnessRmOnATerminalNamesTheLoginsThenRemoves(t *testing.T) {
	p, keychain, config, code := startHarnessRm(t, "fake")

	screen := p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, "Removed Fake Harness.\r\n")

	if got := within(t, "the removal to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if len(keychain.Stored) != 0 || len(config.Harnesses) != 0 {
		t.Errorf("the Keychain holds %v and harnesses = %v, want both empty", keychain.Stored, config.Harnesses)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_HarnessRmAnswerOtherThanYesRemovesNothing(t *testing.T) {
	for _, answer := range []string{"", "n", "maybe"} {
		t.Run("answer "+answer, func(t *testing.T) {
			p, keychain, config, code := startHarnessRm(t, "fake")
			p.readUntil(t, "[y/N] ")

			p.typeKeys(t, answer+"\r")
			p.readUntil(t, "Nothing removed.\r\n")

			if got := within(t, "the removal to end", func() int { return <-code }); got != exitOK {
				t.Errorf("exit code = %d, want %d", got, exitOK)
			}
			if len(keychain.Stored) != 2 || len(config.Harnesses) != 1 {
				t.Errorf("the Keychain holds %v and harnesses = %v, want both as they were", keychain.Stored, config.Harnesses)
			}
		})
	}
}

func TestRemoveQuestion_NamesTheLoginsAndWhetherItIsTheOnlyHarness(t *testing.T) {
	tests := []struct {
		name     string
		question setup.RemoveQuestion
		want     string
	}{
		{name: "no login", question: setup.RemoveQuestion{HarnessID: "fake", Harness: "Fake Harness"}, want: "Remove Fake Harness?"},
		{name: "one login", question: setup.RemoveQuestion{Harness: "Fake Harness", Logins: []string{"acme"}}, want: "Remove Fake Harness? This logs out of acme."},
		{name: "two logins", question: setup.RemoveQuestion{Harness: "Fake Harness", Logins: []string{"acme", "zeta"}}, want: "Remove Fake Harness? This logs out of acme and zeta."},
		{name: "three logins", question: setup.RemoveQuestion{Harness: "Fake Harness", Logins: []string{"acme", "beta", "zeta"}}, want: "Remove Fake Harness? This logs out of acme, beta and zeta."},
		{
			name:     "the only harness",
			question: setup.RemoveQuestion{Harness: "Fake Harness", Only: true},
			want:     "Remove Fake Harness? It is your only harness, so no agent can start until you add one.",
		},
		{name: "a name ng does not support", question: setup.RemoveQuestion{HarnessID: "foo"}, want: "Remove foo?"},
		{name: "a name that is not a plain ID is quoted", question: setup.RemoveQuestion{HarnessID: "a\nb"}, want: `Remove "a\nb"?`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := removeQuestion(tt.question); got != tt.want {
				t.Errorf("removeQuestion = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRun_SetupMenuRemoveGoesBackToTheListWithTheHarnessNotAdded(t *testing.T) {
	keychain := loggedIn()
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
	p, code := startSetupWith(t, config, keychain, fakeHarness{})
	p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "3\r")
	screen := p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, menuPrompt)

	want := "[y/N] y\r\n\r\n✓ Removed the Fake Harness acme login from the Keychain.\r\n✓ Removed Fake Harness.\r\n\r\n" +
		"Harnesses\r\n  - Fake Harness   not added\r\n\r\n  1. Fake Harness\r\n  2. Back\r\n  > "
	if !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want it to end with %q", screen, want)
	}
	if len(keychain.Stored) != 0 || len(config.Harnesses) != 0 {
		t.Errorf("the Keychain holds %v and harnesses = %v, want both empty", keychain.Stored, config.Harnesses)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

func TestRun_SetupMenuRemoveAnsweredNoStaysOnTheHarness(t *testing.T) {
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
	p, code := startSetupWith(t, config, loggedIn(), fakeHarness{})
	p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "3\r")
	p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "n\r")
	screen := p.readUntil(t, menuPrompt)

	if want := "Nothing removed.\r\n\r\nFake Harness\r\n  1. Log in\r\n  2. Log out\r\n  3. Remove\r\n  4. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want it to end with %q", screen, want)
	}
	if len(config.Harnesses) != 1 {
		t.Errorf("harnesses = %v, want fake still added", config.Harnesses)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}
