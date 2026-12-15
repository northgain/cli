package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

//nolint:gochecknoglobals // go test parses flags before any test runs, so a flag is registered at package level
var update = flag.Bool("update", false, "rewrite the golden files with the current output")

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "version prints the version", args: []string{"version"}, wantCode: exitOK},
		{name: "no command prints help", args: nil, wantCode: exitOK},
		{name: "help flag prints help", args: []string{"--help"}, wantCode: exitOK},
		{name: "unknown command fails", args: []string{"nope"}, wantCode: exitError},
		{name: "unknown flag fails", args: []string{"version", "--nope"}, wantCode: exitError},
		{name: "extra argument fails", args: []string{"version", "extra"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			code := Run(t.Context(), tt.args, &stdout, &stderr, "1.2.3")

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_VersionFailsWhenStdoutCannotBeWritten(t *testing.T) {
	var stderr bytes.Buffer

	code := Run(t.Context(), []string{"version"}, failingWriter{}, &stderr, "1.2.3")

	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	golden(t, "stderr", stderr.Bytes())
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantCode   int
		wantStderr string
	}{
		{name: "no error is success", err: nil, wantCode: exitOK},
		{name: "a cancelled command exits 130 and prints nothing", err: fmt.Errorf("start agent: %w", context.Canceled), wantCode: exitCancelled},
		{name: "any other error is printed and fails", err: errors.New("boom"), wantCode: exitError, wantStderr: "ng: boom\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer

			code := exitCode(tt.err, &stderr)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("closed pipe")
}

func golden(t *testing.T, stream string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", filepath.FromSlash(t.Name())+"."+stream+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; run `go test ./internal/cli -update` to write it", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from %s\n got: %q\nwant: %q", stream, path, got, want)
	}
}
