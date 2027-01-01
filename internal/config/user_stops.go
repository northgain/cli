package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/northgain/cli/internal/ng"
)

// userStop is what the file of an agent the user stopped holds.
type userStop struct {
	Token ng.TokenHash `json:"token"`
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
	var saved userStop
	name, err := userStopName(target)
	if err == nil {
		err = checkUsable(ctx, s.dir)
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(filepath.Join(s.dir, name))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err == nil && saved.Token.IsZero() {
		err = errors.New("its file names no agent")
	}
	if err != nil {
		return nil, fmt.Errorf("read whether the user stopped %s: %w", target, err)
	}
	return &ng.UserStop{Token: saved.Token}, nil
}

// SaveUserStop records that the user stopped target, whose hub token's hash is token, private to its user.
func (s State) SaveUserStop(ctx context.Context, target string, token ng.TokenHash) error {
	name, err := userStopName(target)
	if err == nil {
		err = s.save(ctx, name, userStop{Token: token})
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
