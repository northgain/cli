package config

import (
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

func TestAgents(t *testing.T) {
	ids := shippedHarnesses(t)
	shippedHarness := map[string]ng.HarnessSettings{}
	for id, harness := range mustShipped(t).Harness {
		shippedHarness[id] = ng.HarnessSettings{DefaultModel: harness.DefaultModel}
	}
	tests := []struct {
		name     string
		settings string
		want     func(dir string) ng.AgentSettings
	}{
		{
			name:     "a file that sets only what ng writes has every default",
			settings: fmt.Sprintf("harnesses = [%q]\ndefault_harness = %q\n", ids[0], ids[0]),
			want: func(dir string) ng.AgentSettings {
				return ng.AgentSettings{
					File:       ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{ids[0]}, DefaultHarness: ids[0]},
					Harness:    shippedHarness,
					Memory:     "4g",
					PIDs:       1024,
					Ready:      120 * time.Second,
					MaxWorkers: 6,
				}
			},
		},
		{
			name:     "every key is read",
			settings: fmt.Sprintf("[harness.%s]\ndefault_model = \"gpt\"\nargs = [\"--verbose\"]\nenv = { SOME_VAR = \"on\" }\n\n[agents]\nmemory = \"512m\"\npids = 64\nready_seconds = 30\nmax_workers = 2\napprove_requests = true\n\n[git]\nname = \"Dev at Home\"\nemail = \"dev@home.example\"\n", ids[0]),
			want: func(dir string) ng.AgentSettings {
				harnesses := maps.Clone(shippedHarness)
				harnesses[ids[0]] = ng.HarnessSettings{DefaultModel: "gpt", Args: []string{"--verbose"}, Env: map[string]string{"SOME_VAR": "on"}}
				return ng.AgentSettings{
					File:            ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{}},
					Harness:         harnesses,
					Memory:          "512m",
					PIDs:            64,
					Ready:           30 * time.Second,
					MaxWorkers:      2,
					ApproveRequests: true,
					Git:             ng.GitIdentity{Name: "Dev at Home", Email: "dev@home.example"},
				}
			},
		},
		{
			name:     "a git name of only spaces is no name, and an email's spaces are trimmed",
			settings: "[git]\nname = \"  \"\nemail = \" dev@home.example \"\n",
			want: func(dir string) ng.AgentSettings {
				return ng.AgentSettings{
					File:       ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{}},
					Harness:    shippedHarness,
					Memory:     "4g",
					PIDs:       1024,
					Ready:      120 * time.Second,
					MaxWorkers: 6,
					Git:        ng.GitIdentity{Email: "dev@home.example"},
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "config.toml"), tt.settings)

			got, err := New(dir, ids).Agents(t.Context())

			if err != nil {
				t.Fatalf("Agents: %v", err)
			}
			if want := tt.want(dir); !reflect.DeepEqual(got, want) {
				t.Errorf("Agents() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAgents_NoFileIsReportedAsNotThere(t *testing.T) {
	dir := t.TempDir()

	got, err := New(dir, nil).Agents(t.Context())

	if err != nil {
		t.Fatalf("Agents: %v", err)
	}
	if want := (ng.ConfigFile{Path: filepath.Join(dir, "config.toml")}); !reflect.DeepEqual(got.File, want) {
		t.Errorf("File = %+v, want %+v", got.File, want)
	}
}

func TestAgents_RefusesALimitNgCannotUse(t *testing.T) {
	tests := []struct{ name, line, want string }{
		{name: "a wait shorter than a second", line: "ready_seconds = 0", want: "line 2 (last key \"agents.ready_seconds\"): it must be a whole number, 1 or more, not 0"},
		{name: "no workers", line: "max_workers = 0", want: "line 2 (last key \"agents.max_workers\"): it must be a whole number, 1 or more, not 0"},
		{name: "fewer than no workers", line: "max_workers = -1", want: "1 or more, not -1"},
		{name: "a word", line: "max_workers = \"many\"", want: "line 2 (last key \"agents.max_workers\"): it must be a whole number, 1 or more, not many"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "config.toml"), "[agents]\n"+tt.line+"\n")

			_, err := New(dir, nil).Agents(t.Context())

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to say %q", err, tt.want)
			}
		})
	}
}

func TestShipped_LeavesOutEveryKeyWhoseDefaultIsInNg(t *testing.T) {
	for _, key := range []string{"ready_seconds", "max_workers", "approve_requests"} {
		if strings.Contains(string(defaultSettings), key) {
			t.Errorf("the file ng writes holds %s, whose default lives in ng", key)
		}
	}
}
