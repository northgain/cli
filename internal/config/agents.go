package config

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/northgain/cli/internal/ng"
)

var memory = regexp.MustCompile(`^[1-9][0-9]*[mg]$`)

type harnessSettings struct {
	// DefaultModel is empty when the harness picks its own model.
	DefaultModel string `toml:"default_model"`
}

func (h harnessSettings) check() error {
	if !ng.IsModel(h.DefaultModel) {
		return errors.New("default_model must be a model's name, or empty for the harness's own default")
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

// gitSettings is the name and email an agent that clones a repo commits with. Either may be left out, for this Mac's git config to give it.
type gitSettings struct {
	Name  string `toml:"name"`
	Email string `toml:"email"`
}

func (g gitSettings) check() error {
	for _, field := range []struct{ key, value string }{{"name", g.Name}, {"email", g.Email}} {
		if strings.ContainsFunc(field.value, unicode.IsControl) {
			return fmt.Errorf("%s must be one line of text, with no control characters", field.key)
		}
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
	for id, harness := range typed.Harness {
		models[id] = harness.DefaultModel
	}
	return ng.AgentSettings{
		File:          file,
		DefaultModels: models,
		Memory:        typed.Agents.Memory,
		PIDs:          typed.Agents.PIDs,
		Ready:         time.Duration(typed.Agents.ReadySeconds) * time.Second,
		Git:           ng.GitIdentity{Name: typed.Git.Name, Email: typed.Git.Email},
	}, nil
}
