package cli

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/northgain/cli/internal/brain"
)

const (
	brainRepo   = "https://example.test/northgain/brain.git"
	brainDir    = "/home/dev/.local/share/ng/brain"
	firstCommit = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	nextCommit  = "2222222bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// fakeBrainGit is a remote at one commit and at most one clone.
type fakeBrainGit struct {
	origin   string
	occupied bool
	head     string
	remote   string
	refusal  error
	asked    bool
}

func (f *fakeBrainGit) Origin(context.Context, string) (string, bool, error) {
	f.asked = true
	return f.origin, f.occupied, nil
}

func (f *fakeBrainGit) Clone(_ context.Context, repo, _ string) error {
	f.origin, f.occupied, f.head = repo, true, f.remote
	return nil
}

func (f *fakeBrainGit) Fetch(context.Context, string) error {
	return nil
}

func (f *fakeBrainGit) FastForward(context.Context, string) error {
	if f.refusal != nil {
		return f.refusal
	}
	f.head = f.remote
	return nil
}

func (f *fakeBrainGit) Head(context.Context, string) (string, error) {
	return f.head, nil
}

func TestRun_BrainSync(t *testing.T) {
	synced := func() *fakeBrainGit {
		return &fakeBrainGit{origin: brainRepo, occupied: true, head: firstCommit, remote: firstCommit}
	}
	behind := func() *fakeBrainGit {
		return &fakeBrainGit{origin: brainRepo, occupied: true, head: firstCommit, remote: nextCommit}
	}
	diverged := behind()
	diverged.refusal = errors.New("git merge --ff-only: fatal: Not possible to fast-forward, aborting")
	tests := []struct {
		name      string
		args      []string
		git       *fakeBrainGit
		problem   error
		wantCode  int
		wantAsked bool
	}{
		{name: "first run clones the brain", args: []string{"brain", "sync"}, git: &fakeBrainGit{remote: firstCommit}, wantCode: exitOK, wantAsked: true},
		{name: "nothing new says so", args: []string{"brain", "sync"}, git: synced(), wantCode: exitOK, wantAsked: true},
		{name: "new commits are fast-forwarded", args: []string{"brain", "sync"}, git: behind(), wantCode: exitOK, wantAsked: true},
		{name: "first run as JSON carries the same facts", args: []string{"brain", "sync", "--json"}, git: &fakeBrainGit{remote: firstCommit}, wantCode: exitOK, wantAsked: true},
		{name: "new commits as JSON carry both commits", args: []string{"brain", "sync", "--json"}, git: behind(), wantCode: exitOK, wantAsked: true},
		{name: "a clone of another repo fails and names both", args: []string{"brain", "sync"}, git: &fakeBrainGit{origin: "https://example.test/other.git", occupied: true, head: firstCommit}, wantCode: exitError, wantAsked: true},
		{name: "a clone that cannot fast-forward fails with the fix", args: []string{"brain", "sync"}, git: diverged, wantCode: exitError, wantAsked: true},
		{name: "a clone that cannot fast-forward as JSON has the diagnostic", args: []string{"brain", "sync", "--json"}, git: diverged, wantCode: exitError, wantAsked: true},
		{name: "settings that cannot be read fail before git is asked", args: []string{"brain", "sync"}, git: synced(), problem: errors.New("/home/dev/.config/ng/config.toml line 4: dir is set twice"), wantCode: exitError},
		{name: "sync takes no argument", args: []string{"brain", "sync", "now"}, git: synced(), wantCode: exitError},
		{name: "brain with no subcommand prints its help", args: []string{"brain"}, git: synced(), wantCode: exitOK},
		{name: "an unknown brain subcommand fails", args: []string{"brain", "sink"}, git: synced(), wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Brain: Brain{
				Sync: brain.Sync{Git: tt.git}, Repo: brainRepo, Dir: brainDir, Problem: tt.problem,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if tt.git.asked != tt.wantAsked {
				t.Errorf("git was asked = %t, want %t", tt.git.asked, tt.wantAsked)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
