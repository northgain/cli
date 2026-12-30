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
	shippedModels := map[string]string{}
	noExtras := map[string]ng.HarnessExtras{}
	for id, harness := range mustShipped(t).Harness {
		shippedModels[id] = harness.DefaultModel
		noExtras[id] = ng.HarnessExtras{}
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
					File:          ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{ids[0]}, DefaultHarness: ids[0]},
					DefaultModels: shippedModels,
					Extras:        noExtras,
					Memory:        "4g",
					PIDs:          1024,
					Ready:         120 * time.Second,
				}
			},
		},
		{
			name:     "every key is read",
			settings: fmt.Sprintf("[harness.%s]\ndefault_model = \"gpt\"\nargs = [\"--verbose\"]\nenv = { SOME_VAR = \"on\" }\n\n[agents]\nmemory = \"512m\"\npids = 64\nready_seconds = 30\n\n[git]\nname = \"Dev at Home\"\nemail = \"dev@home.example\"\n", ids[0]),
			want: func(dir string) ng.AgentSettings {
				models := maps.Clone(shippedModels)
				models[ids[0]] = "gpt"
				extras := maps.Clone(noExtras)
				extras[ids[0]] = ng.HarnessExtras{Args: []string{"--verbose"}, Env: map[string]string{"SOME_VAR": "on"}}
				return ng.AgentSettings{
					File:          ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{}},
					DefaultModels: models,
					Extras:        extras,
					Memory:        "512m",
					PIDs:          64,
					Ready:         30 * time.Second,
					Git:           ng.GitIdentity{Name: "Dev at Home", Email: "dev@home.example"},
				}
			},
		},
		{
			name:     "a git name of only spaces is no name, and an email's spaces are trimmed",
			settings: "[git]\nname = \"  \"\nemail = \" dev@home.example \"\n",
			want: func(dir string) ng.AgentSettings {
				return ng.AgentSettings{
					File:          ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{}},
					DefaultModels: shippedModels,
					Extras:        noExtras,
					Memory:        "4g",
					PIDs:          1024,
					Ready:         120 * time.Second,
					Git:           ng.GitIdentity{Email: "dev@home.example"},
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

func TestAgents_RefusesAWaitShorterThanASecond(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.toml"), "[agents]\nready_seconds = 0\n")

	_, err := New(dir, nil).Agents(t.Context())

	if err == nil || !strings.Contains(err.Error(), "[agents] ready_seconds must be 1 or more, not 0") {
		t.Errorf("err = %v, want it to say ready_seconds must be 1 or more", err)
	}
}

func TestShipped_LeavesOutEveryKeyWhoseDefaultIsInNg(t *testing.T) {
	if strings.Contains(string(defaultSettings), "ready_seconds") {
		t.Error("the file ng writes holds ready_seconds, whose default lives in ng")
	}
}
