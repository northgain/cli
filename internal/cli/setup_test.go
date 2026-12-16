package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// fakeConfig picks harness once the file exists.
type fakeConfig struct {
	exists  bool
	harness string
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	found := ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists}
	if f.exists {
		found.Harness = f.harness
	}
	return found, nil
}

func (f *fakeConfig) WriteDefault(context.Context) (bool, error) {
	f.exists = true
	return true, nil
}

func (f *fakeConfig) SetHarness(_ context.Context, id string) error {
	f.harness = id
	return nil
}

type fakeKeychain struct {
	stored map[string]string
}

func (f *fakeKeychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	value, ok := f.stored[account]
	return ng.NewSecret(value), ok, nil
}

func (f *fakeKeychain) Set(_ context.Context, account string, secret ng.Secret) error {
	f.stored[account] = secret.Reveal()
	return nil
}

// fakeHarness asks once for a code, and hands back "tok-" and the code.
type fakeHarness struct{}

func (fakeHarness) ID() string   { return "fake" }
func (fakeHarness) Name() string { return "Fake Harness" }

func (fakeHarness) SignIn(ctx context.Context, ask ng.CodeAsker) (ng.Secret, error) {
	code, err := ask.AskCode(ctx, ng.CodeRequest{URL: "https://example.com/sign-in"})
	if err != nil {
		return ng.Secret{}, fmt.Errorf("sign in: %w", err)
	}
	return ng.NewSecret("tok-" + code.Reveal()), nil
}

func (fakeHarness) CheckCredential(credential ng.Secret) error {
	if !strings.HasPrefix(credential.Reveal(), "tok-") {
		return errors.New("the token does not start with tok-")
	}
	return nil
}

func signedIn() *fakeKeychain {
	return &fakeKeychain{stored: map[string]string{"fake": "tok-stored"}}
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
		// unpicked leaves the config file picking no harness.
		unpicked    bool
		color       bool
		wantCode    int
		wantWritten bool
	}{
		{name: "check on a ready Mac exits 0", args: []string{"setup", "--check"}, docker: working, tmux: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "check with open items exits 2 and writes nothing", args: []string{"setup", "--check"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork},
		{name: "check as JSON carries the same facts", args: []string{"setup", "--check", "--json"}, docker: stopped, tmux: missing, unpicked: true, wantCode: exitCheckFoundWork},
		{name: "setup writes the config and is ready", args: []string{"setup"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "setup with no terminal and a program open writes the config and exits 2", args: []string{"setup"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup with no terminal and no harness asks nothing and exits 2", args: []string{"setup"}, docker: working, tmux: working, configExists: true, unpicked: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup as JSON says what it applied", args: []string{"setup", "--json"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "an item ng could not check has no fix line", args: []string{"setup", "--check"}, docker: silent, tmux: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "marks are green and red when color is on", args: []string{"setup", "--check"}, docker: stopped, tmux: working, configExists: true, color: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup takes no argument", args: []string{"setup", "docker"}, docker: working, tmux: working, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := &fakeConfig{exists: tt.configExists, harness: "fake"}
			if tt.unpicked {
				config.harness = ""
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color, Setup: setup.Setup{
				Docker: tt.docker, Tmux: tt.tmux, GitHub: working, Config: config,
				Keychain: signedIn(), Harnesses: []ng.Harness{fakeHarness{}},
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

// startSetup runs ng setup on a terminal, with no harness picked and nothing in the Keychain.
func startSetup(t *testing.T) (prompt, *fakeConfig, *fakeKeychain, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	config := &fakeConfig{exists: true}
	keychain := &fakeKeychain{stored: map[string]string{}}
	working := fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	app := App{Stdout: terminal, Stderr: terminal, Terminal: terminal, Setup: setup.Setup{
		Docker: working, Tmux: working, GitHub: working, Config: config,
		Keychain: keychain, Harnesses: []ng.Harness{fakeHarness{}},
	}}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), []string{"setup"}) }()
	return prompt{keyboard: keyboard, terminal: terminal}, config, keychain, code
}

func TestRun_SetupOnATerminalAsksForTheHarnessThenTheCode(t *testing.T) {
	p, config, keychain, code := startSetup(t)

	screen := p.readUntil(t, "  > ")
	p.typeKeys(t, "7\r")
	screen += p.readUntil(t, "  > ")
	p.typeKeys(t, "1\r")
	screen += p.readUntil(t, "Paste the code: ")
	p.typeKeys(t, "the-code\r")
	screen += p.readUntil(t, "Ready.\r\n")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if config.harness != "fake" || keychain.stored["fake"] != "tok-the-code" {
		t.Errorf("config picks %q and the Keychain holds %v, want the harness and its credential", config.harness, keychain.stored)
	}
	if strings.Contains(screen, "the-code") {
		t.Error("the screen showed the code")
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupCtrlCAtAPromptChangesNothing(t *testing.T) {
	tests := []struct {
		name string
		// pick is typed at the harness question, to reach the code prompt; empty stays at the question.
		pick string
	}{
		{name: "at the harness question"},
		{name: "at the code prompt", pick: "1\r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, config, keychain, code := startSetup(t)
			p.readUntil(t, "  > ")
			if tt.pick != "" {
				p.typeKeys(t, tt.pick)
				p.readUntil(t, "Paste the code: ")
			}

			p.typeKeys(t, "\x03")

			if got := within(t, "setup to end", func() int { return <-code }); got != exitCancelled {
				t.Errorf("exit code = %d, want %d", got, exitCancelled)
			}
			if config.harness != "" || len(keychain.stored) != 0 {
				t.Errorf("config picks %q and the Keychain holds %v, want both left as they were", config.harness, keychain.stored)
			}
		})
	}
}
