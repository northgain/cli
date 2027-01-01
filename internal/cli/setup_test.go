package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

const tokenPrompt = "Paste the token (it will not show): "

func loggedIn() *setuptest.Keychain {
	return &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored"}}
}

func TestRun_Setup(t *testing.T) {
	working := setuptest.Prober{Found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	missing := setuptest.Prober{}
	stopped := setuptest.Prober{Found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect to the Docker daemon"}}
	silent := setuptest.Prober{Found: ng.Probe{State: ng.ProbeFailed, Saw: "no answer after 10s"}}
	tests := []struct {
		name string
		args []string
		// launchd keeps ng run going when it is nil.
		launchd      *ngtest.Launchd
		docker       setuptest.Prober
		github       setuptest.Prober
		configExists bool
		// unadded leaves the config file adding no harness.
		unadded bool
		// prompt is the state of the worker's prompt an older ng wrote. Empty means this Mac has no copy.
		prompt      ng.ShippedState
		color       bool
		wantCode    int
		wantWritten bool
	}{
		{name: "check on a ready Mac exits 0", args: []string{"setup", "--check"}, docker: working, github: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "check with open items exits 2 and writes nothing", args: []string{"setup", "--check"}, docker: stopped, github: missing, wantCode: exitCheckFoundWork},
		{name: "check as JSON carries the same facts", args: []string{"setup", "--check", "--json"}, docker: stopped, github: missing, unadded: true, wantCode: exitCheckFoundWork},
		{name: "setup writes the config and is ready", args: []string{"setup"}, docker: working, github: working, wantCode: exitOK, wantWritten: true},
		{name: "setup with no terminal and a program open writes the config and exits 2", args: []string{"setup"}, docker: stopped, github: missing, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup with no harness warns and exits 0", args: []string{"setup"}, docker: working, github: working, configExists: true, unadded: true, wantCode: exitOK, wantWritten: true},
		{name: "setup as JSON says what it applied", args: []string{"setup", "--json"}, docker: working, github: working, wantCode: exitOK, wantWritten: true},
		{name: "an item ng could not check has no fix line", args: []string{"setup", "--check"}, docker: silent, github: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "marks are green and red when color is on", args: []string{"setup", "--check"}, docker: stopped, github: working, configExists: true, color: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup removes a copy of a kind file ng no longer ships", args: []string{"setup"}, docker: working, github: working, configExists: true, prompt: ng.ShippedOutdated, wantCode: exitOK, wantWritten: true},
		{name: "setup as JSON says which kind file it removed", args: []string{"setup", "--json"}, docker: working, github: working, configExists: true, prompt: ng.ShippedOutdated, wantCode: exitOK, wantWritten: true},
		{name: "check reports a copy of a kind file ng no longer ships and exits 2", args: []string{"setup", "--check"}, docker: working, github: working, configExists: true, prompt: ng.ShippedOutdated, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup installs the LaunchAgent and says where", args: []string{"setup"}, launchd: &ngtest.Launchd{}, docker: working, github: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "setup as JSON says it installed the LaunchAgent", args: []string{"setup", "--json"}, launchd: &ngtest.Launchd{}, docker: working, github: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "check with no LaunchAgent exits 2", args: []string{"setup", "--check"}, launchd: &ngtest.Launchd{}, docker: working, github: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup takes no argument", args: []string{"setup", "docker"}, docker: working, github: working, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := &setuptest.Config{Exists: tt.configExists, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
			if tt.unadded {
				config.Harnesses, config.DefaultHarness = nil, ""
			}
			launchd := tt.launchd
			if launchd == nil {
				launchd = ngtest.KeptGoing()
			}
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color, Setup: setup.Setup{
				KeepRunning: keepRunning(launchd),
				Docker:      tt.docker, GitHub: tt.github, Kinds: workerFiles(ng.ShippedMissing, tt.prompt),
				Machine: setup.Machine{Config: config, Keychain: loggedIn(), Harnesses: []ng.Harness{ngtest.Harness{}}},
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

// keepRunning is what keeps the ng run of a release going, on a Mac whose LaunchAgents are launchd's.
func keepRunning(launchd *ngtest.Launchd) setup.KeepRunning {
	return setup.KeepRunning{LaunchAgent: setuptest.LaunchAgent(), Hub: "ng-hub", Launchd: launchd, Locks: launchd}
}

// workerFiles is the worker's two kind files an older ng wrote, each in the state given.
func workerFiles(agent, prompt ng.ShippedState) *setuptest.Shipped {
	return &setuptest.Shipped{Files: []ng.ShippedFile{
		{Name: "worker/agent.toml", Path: "/home/dev/.config/ng/agents/worker/agent.toml", Retired: true, State: agent},
		{Name: "worker/prompt.md", Path: "/home/dev/.config/ng/agents/worker/prompt.md", Retired: true, State: prompt},
	}}
}

// startSetup runs ng setup on a terminal, with no harness added and nothing in the Keychain.
func startSetup(t *testing.T, harness ngtest.Harness) (prompt, *setuptest.Config, *setuptest.Keychain, <-chan int) {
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
	return startNgWith(t, m, setup.Repos{}, nil, args...)
}

// startNgWith is startNg with repos and the trackers ng ships.
func startNgWith(t *testing.T, m setup.Machine, repos setup.Repos, seeds setup.Shipped, args ...string) (prompt, <-chan int) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	working := setuptest.Prober{Found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
	app := App{
		Stdout: terminal, Stderr: terminal, Terminal: terminal,
		Setup: setup.Setup{
			Machine: m, Mirrors: repos.Mirrors, Kinds: workerFiles(ng.ShippedMissing, ng.ShippedMissing),
			Docker: working, GitHub: working, KeepRunning: keepRunning(ngtest.KeptGoing()),
		},
		Repos: repos,
		Seeds: seeds,
	}
	code := make(chan int, 1)
	go func() { code <- app.Run(t.Context(), args) }()
	return prompt{keyboard: keyboard, terminal: terminal}, code
}

// runNg runs ng with args and no terminal, against m, and returns what it printed and its exit code.
func runNg(t *testing.T, m setup.Machine, args ...string) (stdout, stderr *bytes.Buffer, code int) {
	t.Helper()
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	app := App{Stdout: stdout, Stderr: stderr, Setup: setup.Setup{Machine: m}}
	return stdout, stderr, app.Run(t.Context(), args)
}

// twoLogins is the fake harness added, with providers acme and zeta both logged in with tok-old.
func twoLogins() (setup.Machine, *setuptest.Keychain, *setuptest.Config) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-old", "fake.zeta": "tok-old"}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"}
	return setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{ProviderIDs: []string{"acme", "zeta"}}}}, keychain, config
}

func TestRun_SetupOnATerminalWithNoHarnessAsksOnlyWhatNext(t *testing.T) {
	p, config, keychain, code := startSetup(t, ngtest.Harness{})

	screen := p.readUntil(t, whatNext)
	p.typeKeys(t, "4\r")

	if got := within(t, "setup to end", func() int { return <-code }); got != exitOK {
		t.Errorf("exit code = %d, want %d", got, exitOK)
	}
	if config.Harnesses != nil || len(keychain.Stored) != 0 {
		t.Errorf("config adds %v and the Keychain holds %v, want both left as they were", config.Harnesses, keychain.Stored)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}
