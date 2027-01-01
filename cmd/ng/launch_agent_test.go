package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/launchd"
	"github.com/northgain/cli/internal/ng"
)

func TestWithSearchPath(t *testing.T) {
	tests := []struct {
		name                 string
		installed, terminals bool
		want                 string
	}{
		{name: "a terminal without docker keeps the folder that works", installed: true, want: "installed"},
		{name: "a terminal with another docker keeps the folder that works", installed: true, terminals: true, want: "installed"},
		{name: "docker that moved is looked for where the terminal finds it", terminals: true, want: "terminal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			folder := func(name string, hasDocker bool) string {
				dir := filepath.Join(home, name)
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if hasDocker {
					if err := os.WriteFile(filepath.Join(dir, "docker"), nil, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				return dir
			}
			place := ng.LaunchAgentPlace{Dir: filepath.Join(home, "agents"), Logs: filepath.Join(home, "logs")}
			launchdCLI := launchd.New(&commandtest.Runner{Reply: notLoaded}, place)
			own := place.For(ng.ReleaseHub, "/usr/local/bin/ng")
			before := own
			// None of the system's folders, since the machine the test runs on may have a docker there.
			before.SearchPath = folder("installed", tt.installed)
			if _, err := launchdCLI.Install(t.Context(), before); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", folder("terminal", tt.terminals))

			got := withSearchPath(own, launchdCLI, home)

			if want := ng.LaunchAgentSearchPath(home, filepath.Join(home, tt.want, "docker")); got.SearchPath != want {
				t.Errorf("SearchPath = %q, want %q", got.SearchPath, want)
			}
		})
	}
}

func notLoaded(call commandtest.Call) (command.Result, error) {
	if call.Args[0] == "print" {
		return command.Result{}, &command.ExitError{Name: call.Name, Code: 113}
	}
	return command.Result{}, nil
}
