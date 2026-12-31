package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/checkout"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/git"
	"github.com/northgain/cli/internal/macfile"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/service"
	"github.com/northgain/cli/internal/service/servicetest"
)

func TestCheckAndServiceStart_AgreeOnTheCopiesOfEachRepo(t *testing.T) {
	const api, web = "https://github.com/ngtest/api", "https://github.com/ngtest/web"
	type copied struct{ clone, origin, image string }
	tests := []struct {
		name   string
		copies []copied
		// dir is where both run, below the folder of the clones, and repo is what --repo names.
		dir, repo string
		want      int
	}{
		{name: "two repos may differ", copies: []copied{{"api", api, "redis:8"}, {"web", web, "redis:8.2"}}, repo: "ngtest/web"},
		{name: "two clones of one repo may not", copies: []copied{{"api", api, "redis:8"}, {"api-2", api, "redis:8.2"}}, repo: "ngtest/api", want: 1},
		{name: "a clone inside another repo's is its own", copies: []copied{{"api", api, "redis:8"}, {"api/web", web, "redis:8.2"}}, dir: "api"},
		{name: "a clone inside one of the same repo is not", copies: []copied{{"api", api, "redis:8"}, {"api/two", api, "redis:8.2"}}, dir: "api", want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := t.TempDir()
			for _, c := range tt.copies {
				folder := filepath.Join(src, c.clone, ".ng", "services", "redis-8")
				writeFile(t, filepath.Join(folder, ng.ServiceSettingsName), "image = \""+c.image+"\"\nports = [6379]\n", 0o644)
				writeFile(t, filepath.Join(folder, ng.ServiceScriptName), "#!/bin/sh\n", 0o755)
				cloneOf(t, filepath.Join(src, c.clone), c.origin)
			}
			files, repos, dir := config.New(t.TempDir(), nil), git.New(command.Runner{}), filepath.Join(src, tt.dir)
			docker := &servicetest.Docker{Network: true}
			var out bytes.Buffer
			app := cli.App{
				Stdout: &out, Stderr: &out, Now: func() time.Time { return time.Time{} },
				Checkouts: cli.Checkouts{Check: checkout.Check{Tree: macfile.Files{}, Settings: files, Trackers: files, Git: repos}, Dir: dir},
				Services: cli.ServiceCommands{Dir: dir, Start: service.Start{
					Checkout: service.Checkout{Tree: macfile.Files{}, Settings: files, Git: repos},
					Services: service.Services{Locks: &servicetest.Locks{}, Docker: docker, Containers: docker, Inside: docker, Users: docker},
				}},
			}
			start := []string{"service", "start", "redis-8"}
			if tt.repo != "" {
				start = append(start, "--repo", tt.repo)
			}

			checked, started := app.Run(t.Context(), []string{"check"}), app.Run(t.Context(), start)

			if checked != tt.want || started != tt.want {
				t.Errorf("ng check exited %d and ng %s %d, want both %d:\n%s", checked, strings.Join(start, " "), started, tt.want, out.String())
			}
		})
	}
}

// cloneOf makes dir the top of a clone that says it came from origin.
func cloneOf(t *testing.T, dir, origin string) {
	t.Helper()
	for _, args := range [][]string{{"init", "--quiet", dir}, {"-C", dir, "remote", "add", "origin", origin}} {
		if result, err := (command.Runner{}).Run(t.Context(), "git", args...); err != nil {
			t.Fatalf("git %s: %v", strings.Join(args, " "), result.Explain(err))
		}
	}
}

func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}
