package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/northgain/cli/internal/ng"
)

type userStop struct {
	Token ng.TokenHash `json:"token"`
	At    time.Time    `json:"at"`
}

// userStopName is where ng records that the user stopped target. Each agent has a file of its own, so two stops at once never undo each other.
func userStopName(target string) (string, error) {
	if !ng.IsAgentTarget(target) {
		return "", fmt.Errorf("%s cannot name an agent", target)
	}
	return filepath.Join("stopped", target+".json"), nil
}

// UserStop is the record that the user stopped target, and nil when there is none.
// Unlike the other state files, one ng cannot read is an error, so a worker the user stopped is never taken for one they did not.
func (s State) UserStop(ctx context.Context, target string) (*ng.UserStop, error) {
	name, err := userStopName(target)
	var saved userStop
	var found bool
	if err == nil {
		saved, found, err = readStrict[userStop](ctx, s, name)
	}
	if err == nil && found && saved.Token.IsZero() {
		err = errors.New("its file names no agent")
	}
	if err != nil {
		return nil, fmt.Errorf("read whether the user stopped %s: %w", target, err)
	}
	if !found {
		return nil, nil
	}
	return &ng.UserStop{Token: saved.Token, At: saved.At}, nil
}

// SaveUserStop records that the user stopped target, private to its user.
func (s State) SaveUserStop(ctx context.Context, target string, stop ng.UserStop) error {
	name, err := userStopName(target)
	if err == nil {
		err = s.save(ctx, name, userStop{Token: stop.Token, At: stop.At})
	}
	if err != nil {
		return fmt.Errorf("record that the user stopped %s: %w", target, err)
	}
	return nil
}

// ForgetUserStop removes the record, and does nothing when there is none.
func (s State) ForgetUserStop(ctx context.Context, target string) error {
	name, err := userStopName(target)
	if err == nil {
		err = checkUsable(ctx, s.dir)
	}
	if err == nil {
		err = os.Remove(filepath.Join(s.dir, name))
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forget that the user stopped %s: %w", target, err)
	}
	return nil
}
