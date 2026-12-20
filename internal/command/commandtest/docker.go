package commandtest

import (
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

// Docker runs the real docker, not a fake, with args, fails the test when it fails, and returns what it printed.
func Docker(t *testing.T, args ...string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "docker", args...)
	if err != nil {
		t.Fatalf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
	return result.Stdout
}
