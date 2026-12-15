package cli

import (
	"bytes"
	"context"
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

type fakeConfig struct {
	exists bool
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	return ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists}, nil
}

func (f *fakeConfig) WriteDefault(context.Context) (bool, error) {
	f.exists = true
	return true, nil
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
		color        bool
		wantCode     int
		wantWritten  bool
	}{
		{name: "check on a ready Mac exits 0", args: []string{"setup", "--check"}, docker: working, tmux: working, configExists: true, wantCode: exitOK, wantWritten: true},
		{name: "check with open items exits 2 and writes nothing", args: []string{"setup", "--check"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork},
		{name: "check as JSON carries the same facts", args: []string{"setup", "--check", "--json"}, docker: stopped, tmux: missing, wantCode: exitCheckFoundWork},
		{name: "setup writes the config and is ready", args: []string{"setup"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "setup with a program open writes the config and fails", args: []string{"setup"}, docker: stopped, tmux: missing, wantCode: exitError, wantWritten: true},
		{name: "setup as JSON says what it applied", args: []string{"setup", "--json"}, docker: working, tmux: working, wantCode: exitOK, wantWritten: true},
		{name: "an item ng could not check has no fix line", args: []string{"setup", "--check"}, docker: silent, tmux: working, configExists: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "marks are green and red when color is on", args: []string{"setup", "--check"}, docker: stopped, tmux: working, configExists: true, color: true, wantCode: exitCheckFoundWork, wantWritten: true},
		{name: "setup takes no argument", args: []string{"setup", "docker"}, docker: working, tmux: working, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			config := &fakeConfig{exists: tt.configExists}
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color, Setup: setup.Setup{
				Docker: tt.docker, Tmux: tt.tmux, GitHub: working, Config: config,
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
