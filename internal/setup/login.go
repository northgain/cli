package setup

import (
	"context"
	"errors"

	"github.com/northgain/cli/internal/ng"
)

// ErrNoOneToAsk means a login was asked for with no one to ask, so nothing was changed.
var ErrNoOneToAsk = errors.New("a login needs someone to ask")

// LoginAsker is the person at the terminal, who answers what a login cannot find out by itself.
type LoginAsker interface {
	providerPicker
	tokenAsker
}

// Login logs in to one provider of an added harness, whatever is stored for it now.
type Login struct {
	Machine
}

// LoginInput names the login to run.
type LoginInput struct {
	// Harness is the ID of an added harness.
	Harness string
	// Provider is the ID of one of the harness's providers. Empty means its only one, or the one the person picks.
	Provider string
	// Ask is who the login asks. With none, Run checks the names and changes nothing.
	Ask LoginAsker
}

// LoginResult is the login that was stored.
type LoginResult struct {
	// Harness is the harness's name, as the user is shown it.
	Harness  string
	Provider string
}

// Run checks the names, asks for the token, and stores it in place of the stored login.
// A login that is cancelled leaves the stored one as it was.
func (l Login) Run(ctx context.Context, in LoginInput) (LoginResult, error) {
	harness, err := added(ctx, l.Config, l.Harnesses, in.Harness)
	if err != nil {
		return LoginResult{}, err
	}
	if err := checkProvider(harness, in.Provider); err != nil {
		return LoginResult{}, err
	}
	if in.Ask == nil {
		return LoginResult{}, ErrNoOneToAsk
	}
	provider, err := pickProvider(ctx, in.Ask, harness, in.Provider, false)
	if err != nil {
		return LoginResult{}, err
	}
	if err := login(ctx, l.Keychain, in.Ask, harness, provider); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Harness: harness.Name(), Provider: provider}, nil
}

// added returns the harness with this ID when the config file adds it and ng has it.
func added(ctx context.Context, settings Config, harnesses []ng.Harness, id string) (ng.Harness, error) {
	ids, err := addedIDs(ctx, settings)
	if err != nil {
		return nil, err
	}
	return addedIn(ids, harnesses, id)
}

// addedIn is added for a config file already read, whose harnesses are ids.
func addedIn(ids []string, harnesses []ng.Harness, id string) (ng.Harness, error) {
	var valid []string
	for _, listed := range ids {
		if harness, known := ng.FindHarness(harnesses, listed); known {
			if listed == id {
				return harness, nil
			}
			valid = append(valid, listed)
		}
	}
	return nil, notAdded(id, valid)
}

// notAdded is the error for a name that is not one of the added harnesses in valid.
func notAdded(name string, valid []string) ng.NameError {
	return ng.NameError{What: "an added harness", Name: name, Valid: valid, Empty: "none is added: run ng setup"}
}

// An empty provider passes, because the caller picks one once the names are checked.
func checkProvider(harness ng.Harness, provider string) error {
	if provider == "" {
		return nil
	}
	if _, found := ng.FindProvider(harness, provider); !found {
		return ng.NameError{What: "a provider of " + harness.Name(), Name: provider, Valid: ng.ProviderIDs(harness)}
	}
	return nil
}
