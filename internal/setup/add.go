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
	// LoggingIn says the named harness's login is about to start, and may open the browser.
	LoggingIn(name string) error
	ng.CodeAsker
}

// Add adds a harness ng has to the config file, then offers to log in to it.
type Add struct {
	Config    Config
	Keychain  Keychain
	Harnesses []ng.Harness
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
	// Offered means the person was told it was added and offered the login.
	Offered bool
	// Provider is the one logged in to by this run, and is empty when none was.
	Provider string
	// LoggedIn means a well-formed login to at least one of the harness's providers is stored, as setup's check judges it.
	// It holds only when LoginChecked.
	LoggedIn bool
	// LoginChecked is false when the run stopped before the Keychain answered, so LoggedIn says nothing.
	LoginChecked bool
}

// Run checks the name, adds the harness unless the config file adds it already, and offers the login only to a harness it just added.
// The harness stays added whatever the login does.
func (a Add) Run(ctx context.Context, in AddInput) (AddResult, error) {
	harness, ok := harnessByID(a.Harnesses, in.Harness)
	if !ok {
		valid := make([]string, 0, len(a.Harnesses))
		for _, h := range a.Harnesses {
			valid = append(valid, h.ID())
		}
		return AddResult{}, NameError{What: "a harness ng supports", Name: in.Harness, Valid: valid}
	}
	config, err := readConfig(ctx, a.Config)
	if err != nil {
		return AddResult{}, err
	}
	result := AddResult{HarnessID: harness.ID(), Harness: harness.Name()}
	if !slices.Contains(config.Harnesses, harness.ID()) {
		if err := a.Config.AddHarness(ctx, harness.ID()); err != nil {
			return AddResult{}, fmt.Errorf("add harness: %w", err)
		}
		result.Added = true
	}
	if result.LoggedIn, err = a.loggedIn(ctx, harness); err != nil {
		return result, err
	}
	result.LoginChecked = true
	if !result.Added || in.Ask == nil {
		return result, nil
	}

	providers := harness.Providers()
	result.Offered = true
	i, picked, err := in.Ask.OfferLogin(ctx, harness.Name(), providers)
	switch {
	case err != nil:
		return result, fmt.Errorf("offer the login: %w", err)
	case !picked:
		return result, nil
	case i < 0 || i >= len(providers):
		return result, fmt.Errorf("offer the login: %d is not one of the %d offered", i+1, len(providers))
	}
	if err := loginTo(ctx, a.Keychain, in.Ask, harness, providers[i]); err != nil {
		return result, err
	}
	result.Provider, result.LoggedIn = providers[i], true
	return result, nil
}

func (a Add) loggedIn(ctx context.Context, harness ng.Harness) (bool, error) {
	for _, provider := range harness.Providers() {
		credential, stored, err := a.Keychain.Get(ctx, ng.LoginAccount(harness.ID(), provider))
		switch {
		case err != nil:
			return false, fmt.Errorf("look for a login: %w", err)
		case stored && harness.CheckCredential(provider, credential) == nil:
			return true, nil
		}
	}
	return false, nil
}

// readConfig reads the config file, which only ng setup writes.
func readConfig(ctx context.Context, settings ConfigReader) (ng.ConfigFile, error) {
	config, err := settings.Find(ctx)
	switch {
	case err != nil:
		return ng.ConfigFile{}, fmt.Errorf("read config: %w", err)
	case !config.Exists:
		return ng.ConfigFile{}, fmt.Errorf("%s does not exist: run ng setup", config.Path)
	}
	return config, nil
}
