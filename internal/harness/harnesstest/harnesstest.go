// Package harnesstest holds what the tests of every harness share: the rule its install lines follow, a look into its launch, and how its prompt reads.
package harnesstest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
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

// CheckOpening fails the test unless harness is sent the opening as it starts and never as it resumes, before the settings file's args, one of which could take it for its value.
func CheckOpening(t *testing.T, harness ng.Harness, flags ...string) {
	t.Helper()
	args := []string{"--allow", "one"}

	launch := harness.Launch(ng.LaunchInput{Dir: "/home/agent/scratch", Args: args, Opening: "Begin."})
	silent := harness.Launch(ng.LaunchInput{Dir: "/home/agent/scratch", Args: args})

	want := slices.Concat(silent.Start[:len(silent.Start)-len(args)], flags, []string{"Begin."}, args)
	if !slices.Equal(launch.Start, want) || !slices.Equal(launch.Resume, silent.Resume) {
		t.Errorf("Start = %q and Resume = %q, want %q and %q", launch.Start, launch.Resume, want, silent.Resume)
	}
}

// CheckHub fails the test unless the JSON file harness writes at path holds want at keys for an agent with a hub token, and nothing there for one without.
func CheckHub(t *testing.T, harness ng.Harness, path, want string, keys ...string) {
	t.Helper()
	var wanted any
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	cases := []struct {
		hasToken bool
		want     any
	}{{true, wanted}, {false, nil}}
	for _, tt := range cases {
		launch := harness.Launch(ng.LaunchInput{Dir: "/home/agent/scratch", HasHubToken: tt.hasToken})
		var got any
		if err := json.Unmarshal([]byte(File(t, launch, path)), &got); err != nil {
			t.Fatalf("%s is not JSON: %v", path, err)
		}
		for _, key := range keys {
			object, ok := got.(map[string]any)
			if !ok {
				got = nil
				break
			}
			got = object[key]
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("with HasHubToken %t, %s holds %v at %s, want %v", tt.hasToken, path, got, strings.Join(keys, "."), tt.want)
		}
	}
}

// CheckPrompts reads each screen captured from the real harness, by its file in testdata/prompt, and checks how its prompt stands:
// empty, draft, line for ng's own line and nothing else, or not found.
func CheckPrompts(t *testing.T, harness ng.Harness, want map[string]string) {
	t.Helper()
	for file, stands := range want {
		t.Run(file, func(t *testing.T) {
			prompt := Prompt(t, harness, file)
			got := "draft"
			switch {
			case !prompt.Found():
				got = "not found"
			case prompt.Empty():
				got = "empty"
			case prompt.Holds(ng.WakeLine()):
				got = "line"
			}
			if got != stands {
				t.Errorf("the prompt reads as %s, want %s", got, stands)
			}
		})
	}
}

// Prompt is what harness reads from the screen captured in testdata/prompt/<file>.txt.
func Prompt(t *testing.T, harness ng.Harness, file string) ng.Prompt {
	t.Helper()
	screen, err := os.ReadFile(filepath.Join("testdata", "prompt", file+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return harness.Prompt(string(screen))
}
