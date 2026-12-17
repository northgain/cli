package setup

import (
	"context"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// AddAsker is the person at the terminal, who is offered a login once the harness is added.
type AddAsker interface {
	// OfferLogin says the named harness was added and offers its providers and a skip.
	// It returns the index in providers of the one picked, and false when the person skipped.
	OfferLogin(ctx context.Context, harness string, providers []string) (int, bool, error)
	tokenAsker
}

// Add adds a harness ng has to the config file, then offers to log in to it.
type Add struct {
	Machine
}

// AddInput names the harness to add.
type AddInput struct {
	// Harness is the ID of a harness ng has.
	Harness string
	// Ask is who is offered the login. With none, Run only adds.
	Ask AddAsker
}

// AddResult is what the run did, and is filled in as far as the run got when Run returns an error.
type AddResult struct {
	// HarnessID is the harness's ID, and Harness its name as the user is shown it. Both are empty when nothing was added.
	HarnessID string
	Harness   string
	// Added is false when the config file already added the harness.
	Added bool
	// MadeDefault means the config file named no default harness, so this run made the harness the default.
	MadeDefault bool
	// Offered means the person was told it was added and offered the login.
	Offered bool
	// Provider is the one logged in to by this run, and is empty when none was.
	Provider string
	// Login is CredentialStored when a well-formed login to at least one of the harness's providers is stored, as setup's check judges it,
	// CredentialMissing when none is, and CredentialUnknown when the run stopped before the Keychain answered.
	Login ng.CredentialState
}

// Run checks the name, adds the harness unless the config file adds it already, makes it the default when there is none,
// and offers the login only to a harness it just added. The harness stays added, and the default, whatever the login does.
func (a Add) Run(ctx context.Context, in AddInput) (AddResult, error) {
	harness, ok := harnessByID(a.Harnesses, in.Harness)
	if !ok {
		return AddResult{}, NameError{What: "a harness ng supports", Name: in.Harness, Valid: ng.HarnessIDs(a.Harnesses)}
	}
	config, err := readConfig(ctx, a.Config)
	if err != nil {
		return AddResult{}, err
	}
	result := AddResult{HarnessID: harness.ID(), Harness: harness.Name(), Login: ng.CredentialUnknown}
	if !slices.Contains(config.Harnesses, harness.ID()) {
		if err := a.Config.AddHarness(ctx, harness.ID()); err != nil {
			return AddResult{}, fmt.Errorf("add harness: %w", err)
		}
		result.Added = true
	}
	// Also for a harness added before, so a run that stopped between the two writes is finished by the next.
	if config.DefaultHarness == "" {
		if err := a.Config.SetDefaultHarness(ctx, harness.ID()); err != nil {
			return result, fmt.Errorf("make it the default harness: %w", err)
		}
		result.MadeDefault = true
	}
	found, err := findLogins(ctx, a.Keychain, harness)
	if err != nil {
		return result, err
	}
	if unknown := ng.Unchecked(found); unknown != nil {
		return result, fmt.Errorf("look for a login: %s", unknown.Problem)
	}
	result.Login = ng.CredentialMissing
	if ng.LoggedIn(found) {
		result.Login = ng.CredentialStored
	}
	if !result.Added || in.Ask == nil {
		return result, nil
	}

	providers := ng.ProviderIDs(harness)
	result.Offered = true
	i, picked, err := in.Ask.OfferLogin(ctx, harness.Name(), providers)
	switch {
	case err != nil:
		return result, fmt.Errorf("offer the login: %w", err)
	case !picked:
		return result, nil
	}
	if err := offered(i, len(providers)); err != nil {
		return result, fmt.Errorf("offer the login: %w", err)
	}
	if err := login(ctx, a.Keychain, in.Ask, harness, providers[i]); err != nil {
		return result, err
	}
	result.Provider, result.Login = providers[i], ng.CredentialStored
	return result, nil
}
