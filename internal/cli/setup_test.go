package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

type fakeProber struct {
	found ng.Probe
}

func (f fakeProber) Probe(context.Context) (ng.Probe, error) {
	return f.found, nil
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

func loggedIn() *setuptest.Keychain {
	return &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored"}}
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
		{name: "setup with no harness warns and exits 0", args: []string{"setup"}, docker: working, tmux: working, configExists: true, unadded: true, wantCode: exitOK, wantWritten: true},
		{name: "setup as JSON says what it applied", args: []string{"setup", "--json"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "an item ng could not check has no fix line", args: []string{"setup", "--check"}, docker: silent, tmux: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "marks are green and red when color is on", args: []string{"setup", "--check"}, docker: stopped, tmux: working, configExists: true, color: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup takes no argument", args: []string{"setup", "docker"}, docker: working, tmux: working, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := &setuptest.Config{Exists: tt.configExists, Harnesses: []string{"fake"}}
			if tt.unadded {
				config.Harnesses = nil
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color, Setup: setup.Setup{
				Docker: tt.docker, Tmux: tt.tmux, GitHub: working, Config: config,
				Keychain: loggedIn(), Harnesses: []ng.Harness{fakeHarness{}},
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if config.Exists != tt.wantWritten {
				t.Errorf("config exists = %t, want %t", config.Exists, tt.wantWritten)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

// startSetup runs ng setup on a terminal, with no harness added and nothing in the Keychain.
func startSetup(t *testing.T, harness fakeHarness) (prompt, *setuptest.Config, *setuptest.Keychain, <-chan int) {
	t.Helper()
	config := &setuptest.Config{Exists: true}
	keychain := &setuptest.Keychain{Stored: map[string]string{}}
	p, code := startSetupWith(t, config, keychain, harness)
	return p, config, keychain, code
}

// startSetupWith runs ng setup on a terminal, with every program working.
func startSetupWith(t *testing.T, config *setuptest.Config, keychain *setuptest.Keychain, harnesses ...ng.Harness) (prompt, <-chan int) {
	t.Helper()
	return startNg(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: harnesses}, "setup")
}

// startNg runs ng with args on a terminal, against m and with every program working, and sends its exit code when it ends.
func startNg(t *testing.T, m setup.Machine, args ...string) (prompt, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	working := fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	app := App{
		Stdout: terminal, Stderr: terminal, Terminal: terminal,
		Setup: setup.Setup{Machine: m, Docker: working, Tmux: working, GitHub: working},
	}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), args) }()
	return prompt{keyboard: keyboard, terminal: terminal}, code
}

// twoLogins is the fake harness added, with providers acme and zeta both logged in with tok-old.
func twoLogins() (setup.Machine, *setuptest.Keychain, *setuptest.Config) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-old", "fake.zeta": "tok-old"}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}}
	return setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{fakeHarness{providers: []string{"acme", "zeta"}}}}, keychain, config
}

func TestRun_SetupOnATerminalWithNoHarnessAsksOnlyWhatNext(t *testing.T) {
	p, config, keychain, code := startSetup(t, fakeHarness{})

	screen := p.readUntil(t, whatNext)
	p.typeKeys(t, "2\r")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if config.Harnesses != nil || len(keychain.Stored) != 0 {
		t.Errorf("config adds %v and the Keychain holds %v, want both left as they were", config.Harnesses, keychain.Stored)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}
