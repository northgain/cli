package architecture

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// checksumLine is the line shasum -a 256 writes for the binary, as checksums.txt holds it.
func checksumLine(binary []byte) string {
	sum := sha256.Sum256(binary)
	return hex.EncodeToString(sum[:]) + "  " + ng.ReleaseBinary + "\n"
}

// runScript runs a script and returns what it printed and its exit code, failing the test only if it could not start.
func runScript(t *testing.T, env map[string]string, name string, args ...string) (string, int) {
	t.Helper()
	result, err := command.Runner{}.RunWithOptions(t.Context(), command.Options{Env: env}, name, args...)
	var exit *command.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	code := 0
	if exit != nil {
		code = exit.Code
	}
	return result.Stdout + result.Stderr, code
}
