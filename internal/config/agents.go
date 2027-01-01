package config

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/northgain/cli/internal/ng"
)

var memory = regexp.MustCompile(`^[1-9][0-9]*[mg]$`)

type harnessSettings struct {
	// DefaultModel is empty when the harness picks its own model.
	DefaultModel string            `toml:"default_model"`
	Args         []string          `toml:"args"`
	Env          map[string]string `toml:"env"`
}

func (h harnessSettings) check() error {
	if !ng.IsModel(h.DefaultModel) {
		return errors.New("default_model must be a model's name, or empty for the harness's own default")
	}
	if slices.ContainsFunc(h.Args, ng.HasNUL) {
		return errors.New("args must not hold a NUL character")
	}
	for _, name := range slices.Sorted(maps.Keys(h.Env)) {
		switch {
		case !ng.IsEnvName(name):
			return fmt.Errorf("env names %q, which is not a variable's name", name)
		case ng.HasNUL(h.Env[name]):
			return fmt.Errorf("env.%s must not hold a NUL character", name)
		}
	}
	return nil
}

// defaultReadySeconds is how long a start waits for the harness, when the settings file does not say.
const defaultReadySeconds = 120

// defaultMaxWorkers is how many workers may run at once before an orchestrator's start is refused, when the settings file does not say.
const defaultMaxWorkers = 6

// workerLimit is read with UnmarshalTOML, so a value ng cannot use is refused with its line.
type workerLimit int

// UnmarshalTOML takes a whole number, 1 or more.
func (w *workerLimit) UnmarshalTOML(value any) error {
	most, whole := value.(int64)
	if !whole || most < 1 {
		return fmt.Errorf("it must be a whole number, 1 or more, not %v", value)
	}
	*w = workerLimit(most)
	return nil
}

// agentSettings holds the limits of every agent's container, how long a start waits for its harness, and how many workers may run at once for an orchestrator to start one more.
type agentSettings struct {
	Memory       string      `toml:"memory"`
	PIDs         int         `toml:"pids"`
	ReadySeconds int         `toml:"ready_seconds"`
	MaxWorkers   workerLimit `toml:"max_workers"`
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
	harnesses := make(map[string]ng.HarnessSettings, len(typed.Harness))
	for id, harness := range typed.Harness {
		harnesses[id] = ng.HarnessSettings{DefaultModel: harness.DefaultModel, Args: harness.Args, Env: harness.Env}
	}
	return ng.AgentSettings{
		File:       file,
		Harness:    harnesses,
		Memory:     typed.Agents.Memory,
		PIDs:       typed.Agents.PIDs,
		Ready:      time.Duration(typed.Agents.ReadySeconds) * time.Second,
		MaxWorkers: int(typed.Agents.MaxWorkers),
		Git:        typed.Git.identity(),
	}, nil
}
