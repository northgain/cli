package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" //nolint:depguard // ng must run with its standard input and output on different files, which command.Runner cannot set
	"path/filepath"
	"testing"

	"github.com/creack/pty"

	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/ng"
)

// The test binary runs as ng when this is set, so a test can run ng exactly as a shell does.
const runAsNG = "NG_TEST_RUN_AS_NG"

func TestMain(m *testing.M) {
	if os.Getenv(runAsNG) != "" {
		os.Args = append([]string{"ng"}, os.Args[1:]...)
		main()
	}
	os.Exit(m.Run())
}

func TestHarnessLogin_InputFromDevNullOnATerminalAsksNothingAndExits2(t *testing.T) {
	harness := claudecode.Harness{}.ID()
	home := t.TempDir()
	configDir := filepath.Join(home, ".config", "ng")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(fmt.Sprintf("harnesses = [%q]\n", harness)), 0o600); err != nil {
		t.Fatal(err)
	}
	screen, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = screen.Close() }) //nolint:errcheck // the test is over
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() }) //nolint:errcheck // the test is over
	ng := exec.CommandContext(t.Context(), os.Args[0], "harness", "login", harness)
	ng.Env = []string{runAsNG + "=1", "HOME=" + home}
	ng.Stdin, ng.Stdout, ng.Stderr = devNull, terminal, terminal

	shown := make(chan []byte, 1)
	go func() {
		// The read ends with an error once ng and this test have closed the terminal side; what came before is the screen.
		text, _ := io.ReadAll(screen) //nolint:errcheck // see above
		shown <- text
	}()

	err = ng.Run()
	_ = terminal.Close() //nolint:errcheck // ng is done with it

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Errorf("ng exited with %v, want exit status 2; it showed %q", err, <-shown)
	}
}

func TestShippedConfig_ReadsWithTheHarnessesNgHas(t *testing.T) {
	files := config.New(t.TempDir(), ng.HarnessIDs(harnesses()))
	if _, err := files.WriteDefault(t.Context()); err != nil {
		t.Fatalf("WriteDefault: %v", err)
	}

	found, err := files.Find(t.Context())

	if err != nil || !found.Exists {
		t.Errorf("Find = %+v, %v, want the config ng ships read without error", found, err)
	}
}
