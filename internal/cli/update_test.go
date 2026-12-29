package cli

import (
	"bytes"
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestRun_Update(t *testing.T) {
	released := func() (*setuptest.Releases, *setuptest.Binary) {
		return setuptest.Release("v0.2.0", []byte("new")), &setuptest.Binary{Installed: []byte("old"), Says: "ng v0.2.0"}
	}
	tests := []struct {
		name    string
		args    []string
		version string
		spoil   func(*setuptest.Releases, *setuptest.Binary)

		wantCode    int
		wantUpdated bool
	}{
		{name: "an older release is updated", args: []string{"update"}, version: "v0.1.0", wantCode: exitOK, wantUpdated: true},
		{name: "an update as JSON carries both versions", args: []string{"update", "--json"}, version: "v0.1.0", wantCode: exitOK, wantUpdated: true},
		{name: "the latest release says it is up to date", args: []string{"update"}, version: "v0.2.0", wantCode: exitOK},
		{name: "up to date as JSON", args: []string{"update", "--json"}, version: "v0.2.0", wantCode: exitOK},
		{name: "a build from source is left alone", args: []string{"update"}, version: "(devel)", wantCode: exitError},
		{
			name: "a bad sum fails and says why", args: []string{"update"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(r *setuptest.Releases, _ *setuptest.Binary) { r.Files[ng.ReleaseBinary] = []byte("tampered") },
		},
		{
			name: "a binary that does not run fails and says why", args: []string{"update"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.RunErr = errors.New("exec format error") },
		},
		{
			name: "a folder ng cannot write to fails with the fix", args: []string{"update"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.StageErr = setuptest.ReadOnly() },
		},
		{
			name: "a failure as JSON carries the diagnostic and its fix", args: []string{"update", "--json"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.StageErr = setuptest.ReadOnly() },
		},
		{
			name: "no answer from GitHub fails saying so", args: []string{"update"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(r *setuptest.Releases, _ *setuptest.Binary) {
				r.LatestErr = errors.New("dial tcp: lookup github.test: no such host")
			},
		},
		{
			name: "a program ng cannot find fails before asking GitHub", args: []string{"update"}, version: "v0.1.0", wantCode: exitError,
			spoil: func(r *setuptest.Releases, b *setuptest.Binary) {
				b.PathErr = errors.New("no such file")
				r.LatestErr = errors.New("asked GitHub")
			},
		},
		{name: "update takes no argument", args: []string{"update", "now"}, version: "v0.1.0", wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			releases, binary := released()
			if tt.spoil != nil {
				tt.spoil(releases, binary)
			}
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Version: tt.version, Update: setup.Update{Releases: releases, Binary: binary}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if updated := string(binary.Installed) == "new"; updated != tt.wantUpdated {
				t.Errorf("updated = %t, want %t", updated, tt.wantUpdated)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
