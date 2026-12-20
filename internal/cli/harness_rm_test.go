package cli

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_HarnessRm(t *testing.T) {
	// fake is the default harness.
	added := []string{"fake", "codex"}
	tests := []struct {
		name          string
		args          []string
		removeErr     error
		wantCode      int
		wantStored    map[string]string
		wantHarnesses []string
	}{
		{name: "yes logs out and takes the harness out", args: []string{"harness", "rm", "fake", "--yes"}, wantCode: exitOK, wantStored: map[string]string{}, wantHarnesses: []string{"codex"}},
		{name: "yes as JSON says what it removed", args: []string{"harness", "rm", "fake", "--yes", "--json"}, wantCode: exitOK, wantStored: map[string]string{}, wantHarnesses: []string{"codex"}},
		{name: "a name ng does not support is taken out", args: []string{"harness", "rm", "codex", "--yes"}, wantCode: exitOK, wantStored: map[string]string{"fake.acme": "tok-stored"}, wantHarnesses: []string{"fake"}},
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
			keychain := loggedIn()
			config := &setuptest.Config{Exists: true, Harnesses: slices.Clone(added), DefaultHarness: "fake", RemoveErr: tt.removeErr}
			stdout, stderr, code := runNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{}}}, tt.args...)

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

func TestRun_HarnessRmOnATerminalNamesTheLoginsThenRemoves(t *testing.T) {
	m, keychain, config := twoLogins()
	p, code := startNg(t, m, "harness", "rm", "fake")

	screen := p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, "run ng harness default <harness>\r\n")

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
			m, keychain, config := twoLogins()
			p, code := startNg(t, m, "harness", "rm", "fake")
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
		{name: "no login", question: setup.RemoveQuestion{HarnessID: "fake", Harness: "Harness fake"}, want: "Remove Harness fake?"},
		{name: "one login", question: setup.RemoveQuestion{Harness: "Harness fake", Logins: []string{"acme"}}, want: "Remove Harness fake? This logs out of acme."},
		{name: "two logins", question: setup.RemoveQuestion{Harness: "Harness fake", Logins: []string{"acme", "zeta"}}, want: "Remove Harness fake? This logs out of acme and zeta."},
		{name: "three logins", question: setup.RemoveQuestion{Harness: "Harness fake", Logins: []string{"acme", "beta", "zeta"}}, want: "Remove Harness fake? This logs out of acme, beta and zeta."},
		{
			name:     "the only harness",
			question: setup.RemoveQuestion{Harness: "Harness fake", Only: true},
			want:     "Remove Harness fake? It is your only harness, so no agent can start until you add one.",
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
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	p, code := startSetupWith(t, config, keychain, ngtest.Harness{})
	p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "3\r")
	screen := p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "y\r")
	screen += p.readUntil(t, menuPrompt)

	want := "[y/N] y\r\n\r\n✓ Removed the Harness fake acme login from the Keychain.\r\n✓ Removed Harness fake.\r\n" +
		"✓ Harness fake was the default harness, and now there is none: run ng harness default <harness>\r\n\r\n" +
		"Harnesses\r\n  - Harness fake   not added\r\n\r\n  1. Harness fake\r\n  2. Back\r\n  > "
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
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	p, code := startSetupWith(t, config, loggedIn(), ngtest.Harness{})
	p.readUntil(t, whatNext)
	for _, key := range []string{"1", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}
	p.typeKeys(t, "3\r")
	p.readUntil(t, "[y/N] ")
	p.typeKeys(t, "n\r")
	screen := p.readUntil(t, menuPrompt)

	if want := "Nothing removed.\r\n\r\nHarness fake\r\n  1. Log in\r\n  2. Log out\r\n  3. Remove\r\n  4. Back\r\n  > "; !strings.HasSuffix(screen, want) {
		t.Errorf("screen = %q, want it to end with %q", screen, want)
	}
	if len(config.Harnesses) != 1 {
		t.Errorf("harnesses = %v, want fake still added", config.Harnesses)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}
