package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// ErrNoOneToAsk means a login was asked for with no one to ask, so nothing was changed.
var ErrNoOneToAsk = errors.New("a login needs someone to ask")

// NameError means a name the caller gave is not one the use case can take.
type NameError struct {
	// What is the kind of name it takes, as in "an added harness".
	What string
	// Name is what was given, and is empty when none was.
	Name string
	// Valid is every name it takes. It is empty only when no harness is added.
	Valid []string
}

func (e NameError) Error() string {
	given := "name " + e.What
	if e.Name != "" {
		given = fmt.Sprintf("%q is not %s", e.Name, e.What)
	}
	if len(e.Valid) == 0 {
		return given + ", and none is added: run ng setup"
	}
	valid := make([]string, 0, len(e.Valid))
	// A name from config.toml can hold anything, and a line end or escape in it would change what the terminal shows.
	for _, name := range e.Valid {
		if !ng.IsHarnessID(name) {
			name = strconv.Quote(name)
		}
		valid = append(valid, name)
	}
	return given + ": pick from " + strings.Join(valid, ", ")
}

// LoginAsker is the person at the terminal, who answers what a login cannot find out by itself.
type LoginAsker interface {
	// PickProvider returns the index in providers of the one the person picked to log in to the named harness.
	PickProvider(ctx context.Context, harness string, providers []string) (int, error)
	tokenAsker
}

// Login logs in to one provider of an added harness, whatever is stored for it now.
type Login struct {
	Config    Config
	Keychain  Keychain
	Harnesses []ng.Harness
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
	provider := in.Provider
	providers := ng.ProviderIDs(harness)
	if in.Ask == nil {
		return LoginResult{}, ErrNoOneToAsk
	}
	switch {
	case provider != "":
	case len(providers) == 1:
		provider = providers[0]
	default:
		if provider, err = pickProvider(ctx, in.Ask, harness); err != nil {
			return LoginResult{}, err
		}
	}
	if err := login(ctx, l.Keychain, in.Ask, harness, provider); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Harness: harness.Name(), Provider: provider}, nil
}

// added returns the harness with this ID when the config file adds it and ng has it.
func added(ctx context.Context, settings Config, harnesses []ng.Harness, id string) (ng.Harness, error) {
	config, err := settings.Find(ctx)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var valid []string
	for _, listed := range config.Harnesses {
		harness, known := harnessByID(harnesses, listed)
		switch {
		case !known || slices.Contains(valid, listed):
		case listed == id:
			return harness, nil
		default:
			valid = append(valid, listed)
		}
	}
	return nil, NameError{What: "an added harness", Name: id, Valid: valid}
}

// An empty provider passes, because the caller picks one once the names are checked.
func checkProvider(harness ng.Harness, provider string) error {
	if provider == "" {
		return nil
	}
	if _, found := ng.FindProvider(harness, provider); !found {
		return NameError{What: "a provider of " + harness.Name(), Name: provider, Valid: ng.ProviderIDs(harness)}
	}
	return nil
}
