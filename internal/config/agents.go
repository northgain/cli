package config

import (
	"errors"
	"fmt"
	"regexp"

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

// agentSettings holds the limits of every agent's container.
type agentSettings struct {
	Memory string `toml:"memory"`
	PIDs   int    `toml:"pids"`
}

func (a agentSettings) check() error {
	switch {
	case !memory.MatchString(a.Memory):
		return fmt.Errorf("memory must be a whole number followed by m or g, such as 4g, not %q", a.Memory)
	case a.PIDs < 1:
		return fmt.Errorf("pids must be 1 or more, not %d", a.PIDs)
	}
	return nil
}
