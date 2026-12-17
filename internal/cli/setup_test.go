package cli

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

type fakeProber struct {
	found ng.Probe
}

func (f fakeProber) Probe(context.Context) (ng.Probe, error) {
	return f.found, nil
}

// fakeConfig adds harnesses once the file exists.
type fakeConfig struct {
	exists    bool
	harnesses []string
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	found := ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists}
	if f.exists {
		found.Harnesses = f.harnesses
	}
	return found, nil
}

func (f *fakeConfig) WriteDefault(context.Context) (bool, error) {
	f.exists = true
	return true, nil
}

func (f *fakeConfig) AddHarness(_ context.Context, id string) error {
	f.harnesses = append(f.harnesses, id)
	return nil
}

type fakeKeychain struct {
	stored map[string]string
	// failDelete is an account whose Delete fails.
	failDelete string
	// getErr makes Get fail, as a locked Keychain does.
	getErr bool
}

func (f *fakeKeychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	if f.getErr {
		return ng.Secret{}, false, errors.New("keychain: get " + account + ": locked")
	}
	value, ok := f.stored[account]
	return ng.NewSecret(value), ok, nil
}

func (f *fakeKeychain) Has(_ context.Context, account string) (bool, error) {
	_, ok := f.stored[account]
	return ok, nil
}

func (f *fakeKeychain) Delete(_ context.Context, account string) (bool, error) {
	if account == f.failDelete {
		return false, errors.New("keychain: delete " + account + ": locked")
	}
	_, ok := f.stored[account]
	delete(f.stored, account)
	return ok, nil
}

func (f *fakeKeychain) Set(_ context.Context, account string, secret ng.Secret) error {
	f.stored[account] = secret.Reveal()
	return nil
}

const tokenPrompt = "Paste the token (it will not show): "

// fakeHarness takes a token that starts with "tok-".
// It is "fake", named "Fake Harness", unless id and name say otherwise, and has the one provider "acme" unless providers does.
type fakeHarness struct {
	id        string
	name      string
	providers []string
}

func (f fakeHarness) ID() string {
	if f.id == "" {
		return "fake"
	}
	return f.id
}

func (f fakeHarness) Name() string {
	if f.name == "" {
		return "Fake Harness"
	}
	return f.name
}

func (f fakeHarness) Providers() []ng.Provider {
	ids := f.providers
	if ids == nil {
		ids = []string{"acme"}
	}
	var providers []ng.Provider
	for _, id := range ids {
		providers = append(providers, ng.Provider{
			ID: id, Directions: "  Make a " + id + " token.\n", Credential: "a fake token", Prefix: "tok-",
		})
	}
	return providers
}

func loggedIn() *fakeKeychain {
	return &fakeKeychain{stored: map[string]string{"fake.acme": "tok-stored"}}
}

func TestRun_Setup(t *testing.T) {
	working := fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	missing := fakeProber{}
	stopped := fakeProber{found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect to the Docker daemon"}}
	silent := fakeProber{found: ng.Probe{State: ng.ProbeFailed, Saw: "no answer after 10s"}}
	tests := []struct {
		name         string
		args         []string
		docker       fakeProber
		tmux         fakeProber
		configExists bool
		// unadded leaves the config file adding no harness.
		unadded     bool
		color       bool
		wantCode    int
		wantWritten bool
	}{
		{name: "check on a ready Mac exits 0", args: []string{"setup", "--check"}, docker: working, tmux: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "check with open items exits 2 and writes nothing", args: []string{"setup", "--check"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork},
		{name: "check as JSON carries the same facts", args: []string{"setup", "--check", "--json"}, docker: stopped, tmux: missing, unadded: true, wantCode: exitCheckFoundWork},
		{name: "setup writes the config and is ready", args: []string{"setup"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "setup with no terminal and a program open writes the config and exits 2", args: []string{"setup"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup with no terminal and no harness asks nothing and exits 2", args: []string{"setup"}, docker: working, tmux: working, configExists: true, unadded: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup as JSON says what it applied", args: []string{"setup", "--json"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "an item ng could not check has no fix line", args: []string{"setup", "--check"}, docker: silent, tmux: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "marks are green and red when color is on", args: []string{"setup", "--check"}, docker: stopped, tmux: working, configExists: true, color: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup takes no argument", args: []string{"setup", "docker"}, docker: working, tmux: working, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := &fakeConfig{exists: tt.configExists, harnesses: []string{"fake"}}
			if tt.unadded {
				config.harnesses = nil
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color, Setup: setup.Setup{
				Docker: tt.docker, Tmux: tt.tmux, GitHub: working, Config: config,
				Keychain: loggedIn(), Harnesses: []ng.Harness{fakeHarness{}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if config.exists != tt.wantWritten {
				t.Errorf("config exists = %t, want %t", config.exists, tt.wantWritten)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// startSetup runs ng setup on a terminal, with no harness added and nothing in the Keychain.
func startSetup(t *testing.T, harness fakeHarness) (prompt, *fakeConfig, *fakeKeychain, <-chan int) {
	t.Helper()
	config := &fakeConfig{exists: true}
	keychain := &fakeKeychain{stored: map[string]string{}}
	p, code := startSetupWith(t, config, keychain, harness)
	return p, config, keychain, code
}

// startSetupWith runs ng setup on a terminal, with every program working and the harness use cases its menu runs.
func startSetupWith(t *testing.T, config *fakeConfig, keychain *fakeKeychain, harnesses ...ng.Harness) (prompt, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	working := fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	app := App{
		Stdout: terminal, Stderr: terminal, Terminal: terminal,
		Setup: setup.Setup{
			Docker: working, Tmux: working, GitHub: working, Config: config,
			Keychain: keychain, Harnesses: harnesses,
		},
		Add:    setup.Add{Config: config, Keychain: keychain, Harnesses: harnesses},
		List:   setup.List{Config: config, Keychain: keychain, Harnesses: harnesses},
		Login:  setup.Login{Config: config, Keychain: keychain, Harnesses: harnesses},
		Logout: setup.Logout{Config: config, Keychain: keychain, Harnesses: harnesses},
	}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), []string{"setup"}) }()
	return prompt{keyboard: keyboard, terminal: terminal}, code
}

func TestRun_SetupOnATerminalAsksForTheHarnessThenTheToken(t *testing.T) {
	p, config, keychain, code := startSetup(t, fakeHarness{})

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "7\r")
	screen += p.readUntil(t, "  > ")
	p.typeKeys(t, "1\r")
	screen += p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-the-code\r")
	screen += p.readUntil(t, whatNext)
	p.typeKeys(t, "2\r")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if !slices.Equal(config.harnesses, []string{"fake"}) || keychain.stored["fake.acme"] != "tok-the-code" {
		t.Errorf("config adds %v and the Keychain holds %v, want the harness and its login", config.harnesses, keychain.stored)
	}
	if strings.Contains(screen, "tok-the-code") {
		t.Error("the screen showed the token")
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupCtrlCAtAPromptChangesNothing(t *testing.T) {
	tests := []struct {
		name string
		// pick is typed at the harness question, to reach the token prompt; empty stays at the question.
		pick string
	}{
		{name: "at the harness question"},
		{name: "at the token prompt", pick: "1\r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, config, keychain, code := startSetup(t, fakeHarness{})
			p.readUntil(t, "  > ")
			if tt.pick != "" {
				p.typeKeys(t, tt.pick)
				p.readUntil(t, tokenPrompt)
			}

			p.typeKeys(t, "\x03")

			if got := within(t, "setup to end", func() int { return <-code }); got != exitCancelled {
				t.Errorf("exit code = %d, want %d", got, exitCancelled)
			}
			if config.harnesses != nil || len(keychain.stored) != 0 {
				t.Errorf("config adds %v and the Keychain holds %v, want both left as they were", config.harnesses, keychain.stored)
			}
		})
	}
}

func TestRun_SetupOnATerminalAsksWhichProviderWhenTheHarnessHasSeveral(t *testing.T) {
	p, _, keychain, code := startSetup(t, fakeHarness{providers: []string{"acme", "zeta"}})

	p.readUntil(t, "  > ")
	p.typeKeys(t, "1\r")
	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "2\r")
	p.readUntil(t, tokenPrompt)
	p.typeKeys(t, "tok-the-code\r")
	p.readUntil(t, whatNext)
	p.typeKeys(t, "2\r")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if want := "Pick the provider to log in to Fake Harness with:\r\n  1. acme\r\n  2. zeta\r\n"; !strings.Contains(screen, want) {
		t.Errorf("screen = %q, want it to offer the providers", screen)
	}
	if keychain.stored["fake.zeta"] != "tok-the-code" {
		t.Errorf("the Keychain holds %v, want the login under fake.zeta", keychain.stored)
	}
}
