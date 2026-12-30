// Package harnesstest holds what the tests of every harness share: the rule its install lines follow, and a look into its launch.
package harnesstest

import (
	"regexp"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

var pipedToShell = regexp.MustCompile(`\|\s*(ba)?sh\b`)

// CheckInstall fails the test unless harness's install lines pin a version and a sha256 in ARGs that start with prefix, check the sum, and pipe no download into a shell.
func CheckInstall(t *testing.T, harness ng.Harness, prefix string) {
	t.Helper()
	install := harness.Install()
	pins := []string{
		`(?m)^ARG ` + prefix + `_VERSION=[0-9]+\.[0-9]+\.[0-9]+$`,
		`(?m)^ARG ` + prefix + `_SHA256=[0-9a-f]{64}$`,
		`sha256sum -c`,
	}
	for _, pin := range pins {
		if !regexp.MustCompile(pin).MatchString(install) {
			t.Errorf("Install() does not match %s:\n%s", pin, install)
		}
	}
	if pipedToShell.MatchString(install) {
		t.Errorf("Install() pipes a download into a shell:\n%s", install)
	}
}

// File is the content of the file launch writes at path, and fails the test when it writes none there.
func File(t *testing.T, launch ng.Launch, path string) string {
	t.Helper()
	for _, file := range launch.Files {
		if file.Path == path {
			return file.Content
		}
	}
	t.Fatalf("Launch has no file %s", path)
	return ""
}

// CheckArgs fails the test unless harness passes the settings file's args after its own flags, on start and on resume.
func CheckArgs(t *testing.T, harness ng.Harness) {
	t.Helper()
	args := []string{"--verbose", "two words"}

	launch := harness.Launch(ng.LaunchInput{Model: "some-model", Dir: "/home/agent/scratch", Args: args})

	for name, command := range map[string][]string{"Start": launch.Start, "Resume": launch.Resume} {
		if len(command) < len(args) || !slices.Equal(command[len(command)-len(args):], args) {
			t.Errorf("%s = %q, want it to end with %q", name, command, args)
		}
	}
}
