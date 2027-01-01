package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

//nolint:gochecknoglobals // go test parses flags before any test runs, so a flag is registered at package level
var update = flag.Bool("update", false, "rewrite the golden files with the current output")

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		color    bool
		wantCode int
	}{
		{name: "version prints the version", args: []string{"version"}, wantCode: exitOK},
		{name: "no command prints help", args: nil, wantCode: exitOK},
		{name: "no command prints a colored banner when color is on", args: nil, color: true, wantCode: exitOK},
		{name: "help for a command prints its help", args: []string{"help", "version"}, wantCode: exitOK},
		{name: "help for an unknown topic fails", args: []string{"help", "nope"}, wantCode: exitError},
		{name: "a mistyped command gets a suggestion", args: []string{"versio"}, wantCode: exitError},
		{name: "a group with no subcommand prints its help", args: []string{"completion"}, wantCode: exitOK},
		{name: "an unknown subcommand of a group fails", args: []string{"completion", "nope"}, wantCode: exitError},
		{name: "unknown command fails", args: []string{"nope"}, wantCode: exitError},
		{name: "unknown flag fails", args: []string{"version", "--nope"}, wantCode: exitError},
		{name: "extra argument fails", args: []string{"version", "extra"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			app := App{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Color: tt.color}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_OnlyNgAloneOpensTheScreen(t *testing.T) {
	failed := errors.New("the terminal is gone")
	tests := []struct {
		name     string
		args     []string
		fails    error
		want     bool
		wantCode int
	}{
		{name: "no command", want: true},
		{name: "no command, and the screen fails", fails: failed, want: true, wantCode: exitError},
		{name: "--help", args: []string{"--help"}},
		{name: "a mistyped command", args: []string{"nope"}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opened := false
			app := App{Live: func(context.Context) ([]ng.Diagnostic, error) { opened = true; return nil, tt.fails }}

			code := app.Run(t.Context(), tt.args)

			if opened != tt.want || code != tt.wantCode {
				t.Errorf("opened the screen: %t, exit code %d; want %t and %d", opened, code, tt.want, tt.wantCode)
			}
		})
	}
}

func TestRun_TheScreenSaysWhatAStartItCancelledLeftBehindEvenOnCtrlC(t *testing.T) {
	left := ng.Diagnostic{Severity: ng.SeverityError, Summary: "The container of worker scratch may still be there, holding a login", Detail: "remove ng-scratch: the daemon did not answer", Fix: "ng rm scratch"}
	var stdout bytes.Buffer
	app := App{Stdout: &stdout, Live: func(context.Context) ([]ng.Diagnostic, error) { return []ng.Diagnostic{left}, context.Canceled }}

	code := app.Run(t.Context(), nil)

	if code != exitCancelled {
		t.Errorf("exit code = %d, want %d", code, exitCancelled)
	}
	golden(t, "stdout", stdout.Bytes())
}

func TestRun_VersionFailsWhenStdoutCannotBeWritten(t *testing.T) {
	var stderr bytes.Buffer

	app := App{Stdout: failingWriter{}, Stderr: &stderr, Version: "1.2.3"}

	code := app.Run(t.Context(), []string{"version"})

	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	golden(t, "stderr", stderr.Bytes())
}

func TestRun_ZeroAppDiscardsOutput(t *testing.T) {
	code := App{}.Run(t.Context(), []string{"version"})

	if code != exitOK {
		t.Errorf("exit code = %d, want %d", code, exitOK)
	}
}

func TestExecute_CancelledCommandExits130AndPrintsNothing(t *testing.T) {
	root := newRootCommand(App{Version: "1.2.3"})
	root.AddCommand(&cobra.Command{
		Use:  "wait",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			<-cmd.Context().Done()
			return fmt.Errorf("wait: %w", cmd.Context().Err())
		},
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer

	code := execute(ctx, root, []string{"wait"}, &stdout, &stderr)

	if code != exitCancelled {
		t.Errorf("exit code = %d, want %d", code, exitCancelled)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("printed stdout %q and stderr %q, want nothing", stdout.String(), stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("closed pipe")
}

// golden compares a stream with its file, and a stream with no file must be empty, so an empty stream needs no file.
func golden(t *testing.T, stream string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", filepath.FromSlash(t.Name())+"."+stream+".golden")
	if *update {
		writeGolden(t, path, got)
	}
	want, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(got) > 0:
		t.Fatalf("%v; run `go test ./internal/cli -update` to write it", err)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from %s\n got: %q\nwant: %q", stream, path, got, want)
	}
}

func writeGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if len(got) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, got, 0o644); err != nil {
		t.Fatal(err)
	}
}
