package setup

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

const (
	oldBinary = "ng v0.1.0"
	newBinary = "ng v0.2.0"
)

// releasedMac is a Mac running ng v0.1.0, installed at setuptest.BinaryPath, where v0.2.0 is released and says what it is.
func releasedMac() (Update, *setuptest.Releases, *setuptest.Binary) {
	releases := setuptest.Release("v0.2.0", []byte(newBinary))
	binary := &setuptest.Binary{Installed: []byte(oldBinary), Says: "ng v0.2.0"}
	return Update{Releases: releases, Binary: binary}, releases, binary
}

func TestUpdate_InstallsTheLatestReleaseAndASecondRunChangesNothing(t *testing.T) {
	update, releases, binary := releasedMac()

	first, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	second, err := update.Run(t.Context(), UpdateInput{Version: "v0.2.0"})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}

	if want := (UpdateResult{Path: setuptest.BinaryPath, Before: "v0.1.0", After: "v0.2.0", Updated: true}); !reflect.DeepEqual(first, want) {
		t.Errorf("first result = %+v, want %+v", first, want)
	}
	if want := (UpdateResult{Path: setuptest.BinaryPath, Before: "v0.2.0", After: "v0.2.0"}); !reflect.DeepEqual(second, want) {
		t.Errorf("second result = %+v, want %+v", second, want)
	}
	if string(binary.Installed) != newBinary || len(binary.Staged) != 0 {
		t.Errorf("installed %q with %d staged, want the new binary and nothing staged", binary.Installed, len(binary.Staged))
	}
	if want := []string{"v0.2.0/" + ng.ReleaseChecksums, "v0.2.0/" + ng.ReleaseBinary}; !slices.Equal(releases.Downloaded, want) {
		t.Errorf("downloaded %q, want %q only, on the first run", releases.Downloaded, want)
	}
}

func TestUpdate_ARunningReleaseNewerThanTheLatestChangesNothing(t *testing.T) {
	update, releases, binary := releasedMac()

	got, err := update.Run(t.Context(), UpdateInput{Version: "v0.3.0"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (UpdateResult{Path: setuptest.BinaryPath, Before: "v0.3.0", After: "v0.3.0"}); !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if len(releases.Downloaded) != 0 || string(binary.Installed) != oldBinary {
		t.Errorf("downloaded %q and installed %q, want nothing downloaded or changed", releases.Downloaded, binary.Installed)
	}
}

func TestUpdate_ABuildFromSourceIsRefusedBeforeAskingForTheLatestRelease(t *testing.T) {
	update, releases, binary := releasedMac()
	releases.LatestErr = errors.New("no network")

	got, err := update.Run(t.Context(), UpdateInput{Version: "(devel)"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !got.Failed() || got.Updated || got.After != "(devel)" || got.Diagnostics[0].Reason != ng.ReasonUnusable {
		t.Errorf("result = %+v, want a refusal that changed nothing", got)
	}
	if string(binary.Installed) != oldBinary {
		t.Errorf("installed %q, want it unchanged", binary.Installed)
	}
}

func TestUpdate_ProblemsChangeNothingAndSayWhy(t *testing.T) {
	tests := []struct {
		name        string
		spoil       func(*setuptest.Releases, *setuptest.Binary)
		wantSummary string
		wantFix     string
	}{
		{
			name:        "a binary that does not match its checksum",
			spoil:       func(r *setuptest.Releases, _ *setuptest.Binary) { r.Files[ng.ReleaseBinary] = []byte("tampered") },
			wantSummary: "The download of ng v0.2.0 does not match its checksum",
			wantFix:     "ng update",
		},
		{
			name:        "a binary that does not run",
			spoil:       func(_ *setuptest.Releases, b *setuptest.Binary) { b.RunErr = errors.New("exec format error") },
			wantSummary: "ng v0.2.0 does not run on this Mac, so ng update leaves ng as it is",
		},
		{
			name:        "a binary that says another version",
			spoil:       func(_ *setuptest.Releases, b *setuptest.Binary) { b.Says = "ng v0.1.9" },
			wantSummary: "The download of ng v0.2.0 says it is another version, so ng update leaves ng as it is",
		},
		{
			name:        "a folder ng cannot write to",
			spoil:       func(_ *setuptest.Releases, b *setuptest.Binary) { b.StageErr = setuptest.ReadOnly() },
			wantSummary: "ng cannot write to /usr/local/bin, where it is installed",
			wantFix:     "sudo /usr/local/bin/ng update",
		},
		{
			name: "a folder ng can write a file to and still cannot move it in",
			spoil: func(_ *setuptest.Releases, b *setuptest.Binary) {
				b.ReplaceErr = &fs.PathError{Op: "rename", Path: setuptest.BinaryPath, Err: fs.ErrPermission}
			},
			wantSummary: "ng cannot write to /usr/local/bin, where it is installed",
			wantFix:     "sudo /usr/local/bin/ng update",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			update, releases, binary := releasedMac()
			tt.spoil(releases, binary)

			got, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !got.Failed() || got.Updated || got.After != "v0.1.0" || len(got.Diagnostics) != 1 {
				t.Fatalf("result = %+v, want one refusal that left v0.1.0", got)
			}
			if d := got.Diagnostics[0]; d.Summary != tt.wantSummary || d.Fix != tt.wantFix || d.Detail == "" {
				t.Errorf("diagnostic = %+v, want summary %q, fix %q and a detail", d, tt.wantSummary, tt.wantFix)
			}
			if string(binary.Installed) != oldBinary || len(binary.Staged) != 0 {
				t.Errorf("installed %q with %d staged, want the old binary and nothing left staged", binary.Installed, len(binary.Staged))
			}
		})
	}
}

func TestUpdate_ADownloadThatPrintsNoVersionInTimeDoesNotRun(t *testing.T) {
	update, _, binary := releasedMac()
	update.VersionTimeout = time.Millisecond
	binary.Hangs = true

	got, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Diagnostics) != 1 || !strings.Contains(got.Diagnostics[0].Detail, "no version within 1ms") {
		t.Errorf("diagnostics = %+v, want one saying it printed no version within 1ms", got.Diagnostics)
	}
	if string(binary.Installed) != oldBinary || len(binary.Staged) != 0 {
		t.Errorf("installed %q with %d staged, want the old binary and nothing left staged", binary.Installed, len(binary.Staged))
	}
}

func TestUpdate_WhatADownloadThatDoesNotRunSaysIsShownWithoutControlCharacters(t *testing.T) {
	update, _, binary := releasedMac()
	binary.RunErr = errors.New("exit status 1: \x1b]0;owned\x07")

	got, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})

	if err != nil || len(got.Diagnostics) != 1 || strings.ContainsAny(got.Diagnostics[0].Detail, "\x1b\x07") {
		t.Errorf("Run = %+v, %v, want one diagnostic with no control character", got, err)
	}
}

func TestUpdate_CancelledWhileTheDownloadRunsIsCancelledAndChangesNothing(t *testing.T) {
	update, _, binary := releasedMac()
	binary.RunErr = errors.New("signal: killed")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	got, err := update.Run(ctx, UpdateInput{Version: "v0.1.0"})

	if !errors.Is(err, context.Canceled) || len(got.Diagnostics) != 0 {
		t.Errorf("Run = %+v, %v, want context.Canceled and no diagnostic", got, err)
	}
	if string(binary.Installed) != oldBinary || len(binary.Staged) != 0 {
		t.Errorf("installed %q with %d staged, want the old binary and nothing left staged", binary.Installed, len(binary.Staged))
	}
}

func TestUpdate_AStagedProgramItCannotRemoveIsAnErrorThatKeepsWhyItStopped(t *testing.T) {
	update, _, binary := releasedMac()
	binary.Says = "ng v0.1.9"
	binary.DiscardErr = errors.New("device busy")

	got, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})

	if err == nil || !strings.Contains(err.Error(), "device busy") {
		t.Errorf("err = %v, want one saying device busy", err)
	}
	if !got.Failed() || got.Updated || string(binary.Installed) != oldBinary {
		t.Errorf("result = %+v with %q installed, want the refusal kept and the old binary", got, binary.Installed)
	}
}

func TestUpdate_AFailureItCannotExplainIsAnErrorAndChangesNothing(t *testing.T) {
	tests := []struct {
		name  string
		spoil func(*setuptest.Releases, *setuptest.Binary)
		want  string
	}{
		{name: "this program's file cannot be found", spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.PathErr = errors.New("no such file") }, want: "no such file"},
		{name: "the latest release cannot be read", spoil: func(r *setuptest.Releases, _ *setuptest.Binary) { r.LatestErr = errors.New("connection refused") }, want: "connection refused"},
		{name: "a file cannot be downloaded", spoil: func(r *setuptest.Releases, _ *setuptest.Binary) {
			r.DownloadErr = errors.New("503 Service Unavailable")
		}, want: "503 Service Unavailable"},
		{name: "staging fails for another reason", spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.StageErr = errors.New("disk full") }, want: "disk full"},
		{name: "the move fails for another reason", spoil: func(_ *setuptest.Releases, b *setuptest.Binary) { b.ReplaceErr = errors.New("disk full") }, want: "disk full"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			update, releases, binary := releasedMac()
			tt.spoil(releases, binary)

			_, err := update.Run(t.Context(), UpdateInput{Version: "v0.1.0"})

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one saying %q", err, tt.want)
			}
			if string(binary.Installed) != oldBinary || len(binary.Staged) != 0 {
				t.Errorf("installed %q with %d staged, want the old binary and nothing left staged", binary.Installed, len(binary.Staged))
			}
		})
	}
}
