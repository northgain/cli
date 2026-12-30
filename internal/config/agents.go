package config

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
)

var (
	memory = regexp.MustCompile(`^[1-9][0-9]*[mg]$`)
	// envName is a variable's name as a shell takes it, so env reads NAME=value as a variable and never as an option or the command.
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type harnessSettings struct {
	// DefaultModel is empty when the harness picks its own model.
	DefaultModel string            `toml:"default_model"`
	Args         []string          `toml:"args"`
	Env          map[string]string `toml:"env"`
}

// nul ends a C string, so a process could never be handed a value that holds it.
const nul = "\x00"

func (h harnessSettings) check() error {
	if !ng.IsModel(h.DefaultModel) {
		return errors.New("default_model must be a model's name, or empty for the harness's own default")
	}
	if slices.ContainsFunc(h.Args, func(arg string) bool { return strings.Contains(arg, nul) }) {
		return errors.New("args must not hold a NUL character")
	}
	for _, name := range slices.Sorted(maps.Keys(h.Env)) {
		switch {
		case !envName.MatchString(name):
			return fmt.Errorf("env names %q, which is not a variable's name", name)
		case strings.Contains(h.Env[name], nul):
			return fmt.Errorf("env.%s must not hold a NUL character", name)
		}
	}
	return nil
}

// defaultReadySeconds is how long a start waits for the harness, when the settings file does not say.
const defaultReadySeconds = 120

// agentSettings holds the limits of every agent's container, and how long a start waits for its harness.
type agentSettings struct {
	Memory       string `toml:"memory"`
	PIDs         int    `toml:"pids"`
	ReadySeconds int    `toml:"ready_seconds"`
}

func (a agentSettings) check() error {
	switch {
	case !memory.MatchString(a.Memory):
		return fmt.Errorf("memory must be a whole number followed by m or g, such as 4g, not %q", a.Memory)
	case a.PIDs < 1:
		return fmt.Errorf("pids must be 1 or more, not %d", a.PIDs)
	case a.ReadySeconds < 1:
		return fmt.Errorf("ready_seconds must be 1 or more, not %d", a.ReadySeconds)
	}
	return nil
}

// Agents reads what every agent's start needs. A file that is not there is reported, not an error, as Find reports it.
func (f Files) Agents(ctx context.Context) (ng.AgentSettings, error) {
	file, err := f.Find(ctx)
	if err != nil || !file.Exists {
		return ng.AgentSettings{File: file}, err
	}
	typed, err := f.read(file.Path)
	if err != nil {
		return ng.AgentSettings{File: file}, err
	}
	models := make(map[string]string, len(typed.Harness))
	extras := make(map[string]ng.HarnessExtras, len(typed.Harness))
	for id, harness := range typed.Harness {
		models[id] = harness.DefaultModel
		extras[id] = ng.HarnessExtras{Args: harness.Args, Env: harness.Env}
	}
	return ng.AgentSettings{
		File:          file,
		DefaultModels: models,
		Extras:        extras,
		Memory:        typed.Agents.Memory,
		PIDs:          typed.Agents.PIDs,
		Ready:         time.Duration(typed.Agents.ReadySeconds) * time.Second,
		Git:           typed.Git.identity(),
	}, nil
}
