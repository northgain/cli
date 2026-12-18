package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

var errKeychainSilent = errors.New("the Keychain did not answer, so nothing was removed")

// RemoveAsker is the person at the terminal, who confirms the removal.
type RemoveAsker interface {
	ConfirmRemove(ctx context.Context, question RemoveQuestion) (bool, error)
}

// RemoveQuestion is what the person is asked before a harness is removed.
type RemoveQuestion struct {
	HarnessID string
	// Harness is the harness's name as the user is shown it, and is empty for a harness ng does not support.
	Harness string
	// Logins are the providers whose stored login the removal logs out of.
	Logins []string
	// Only means no other harness ng supports is added, so no agent can start after the removal.
	Only bool
}

// Remove logs out of every provider of an added harness, then takes it out of the config file.
type Remove struct {
	Machine
}

// RemoveInput names the harness to remove.
type RemoveInput struct {
	// Harness is an ID the config file adds, also one ng does not support.
	Harness string
	// Yes removes without asking for confirmation.
	Yes bool
	// Ask is who confirms. With none and no Yes, Run checks the name and removes nothing.
	Ask RemoveAsker
}

// RemoveResult is what the run did, and is filled in as far as the run got when Run returns an error.
type RemoveResult struct {
	// HarnessID is the harness's ID, and Harness its name as the user is shown it, empty for a harness ng does not support.
	HarnessID string
	Harness   string
	// Removed and Gone are providers.
	Removed []string
	Gone    []string
	// NoDefault means the harness was the default, so the config file now names none.
	NoDefault bool
	TakenOut  bool
	Declined  bool
}

// Run checks the name, finds which logins are stored, confirms, logs out of each, then takes the harness out of the config file.
// The logins go first, then the default when the harness is it, so a run that stops part way leaves the harness added, and the next run finishes it.
// It never makes another harness the default.
func (r Remove) Run(ctx context.Context, in RemoveInput) (RemoveResult, error) {
	config, err := readConfig(ctx, r.Config)
	if err != nil {
		return RemoveResult{}, err
	}
	ids := unique(config.Harnesses)
	if in.Harness == "" || !slices.Contains(ids, in.Harness) {
		return RemoveResult{}, notAdded(in.Harness, ids)
	}
	if in.Ask == nil && !in.Yes {
		return RemoveResult{}, ng.ErrNoOneToAsk
	}
	harness, supported := ng.FindHarness(r.Harnesses, in.Harness)
	result := RemoveResult{HarnessID: in.Harness}
	question := RemoveQuestion{HarnessID: in.Harness}
	if supported {
		result.Harness, question.Harness = harness.Name(), harness.Name()
		// Looked up before anything changes, so a Keychain that does not answer stops the run with nothing removed.
		if question.Logins, _, err = storedLogins(ctx, r.Keychain, harness.ID(), ng.ProviderIDs(harness)); err != nil {
			return RemoveResult{}, fmt.Errorf("%w: %w", errKeychainSilent, err)
		}
		question.Only = r.onlySupported(ids, harness.ID())
	}
	if !in.Yes {
		yes, err := in.Ask.ConfirmRemove(ctx, question)
		if err != nil {
			return RemoveResult{}, fmt.Errorf("confirm the removal: %w", err)
		}
		if !yes {
			result.Declined = true
			return result, nil
		}
	}
	if supported {
		loggedOut, err := Logout(r).Run(ctx, LogoutInput{Harness: harness.ID(), Yes: true})
		result.Removed, result.Gone = loggedOut.Removed, loggedOut.Gone
		if err != nil {
			return result, err
		}
	}
	if config.DefaultHarness == in.Harness {
		if err := r.Config.SetDefaultHarness(ctx, ""); err != nil {
			return result, fmt.Errorf("remove harness: %w", err)
		}
		result.NoDefault = true
	}
	if err := r.Config.RemoveHarness(ctx, in.Harness); err != nil {
		return result, fmt.Errorf("remove harness: %w", err)
	}
	result.TakenOut = true
	return result, nil
}

// onlySupported reports whether id is the one harness listed that ng supports, since a name it does not support cannot start an agent.
func (r Remove) onlySupported(listed []string, id string) bool {
	for _, other := range listed {
		if _, supported := ng.FindHarness(r.Harnesses, other); supported && other != id {
			return false
		}
	}
	return true
}
