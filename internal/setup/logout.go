package setup

import (
	"context"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// Logins are the logins stored in the Keychain, looked at and removed without reading the secret.
type Logins interface {
	Has(ctx context.Context, account string) (bool, error)
	// Delete reports false when there was nothing to remove.
	Delete(ctx context.Context, account string) (removed bool, err error)
}

// LogoutAsker is the person at the terminal, who picks the provider and confirms the logout.
type LogoutAsker interface {
	// PickProvider returns the index in providers of the one the person picked to log out of.
	PickProvider(ctx context.Context, harness string, providers []string) (int, error)
	// ConfirmLogout reports whether the person wants the named harness's login to provider removed.
	ConfirmLogout(ctx context.Context, harness, provider string) (bool, error)
}

// Logout removes logins of an added harness from the Keychain, and leaves the harness added.
type Logout struct {
	Config    Config
	Keychain  Logins
	Harnesses []ng.Harness
}

// LogoutInput names the logins to remove.
type LogoutInput struct {
	// Harness is the ID of an added harness.
	Harness string
	// Provider is the ID of one of the harness's providers. Empty means its only one, the one the person picks, or with Yes every one.
	Provider string
	// Yes removes without asking for confirmation.
	Yes bool
	// Ask is who the logout asks. With none and no Yes, Run checks the names and removes nothing.
	Ask LogoutAsker
}

// LogoutResult says what happened to each login the logout was for.
type LogoutResult struct {
	// HarnessID is the harness's ID, and Harness its name as the user is shown it.
	HarnessID string
	Harness   string
	// Removed and Gone are providers: those whose login was removed, and those that had none to remove.
	Removed []string
	Gone    []string
	// Declined means the person said no, and nothing was removed.
	Declined bool
}

// Run checks the names, finds which of the logins are stored, confirms, and removes them.
// Logins that are all gone already are reported, and nothing is asked.
func (l Logout) Run(ctx context.Context, in LogoutInput) (LogoutResult, error) {
	harness, err := added(ctx, l.Config, l.Harnesses, in.Harness)
	if err != nil {
		return LogoutResult{}, err
	}
	if err := checkProvider(harness, in.Provider); err != nil {
		return LogoutResult{}, err
	}
	if in.Ask == nil && !in.Yes {
		return LogoutResult{}, ErrNoOneToAsk
	}
	providers, err := logoutProviders(ctx, harness, in)
	if err != nil {
		return LogoutResult{}, err
	}
	result := LogoutResult{HarnessID: harness.ID(), Harness: harness.Name()}
	var stored []string
	for _, provider := range providers {
		has, err := l.Keychain.Has(ctx, ng.LoginAccount(harness.ID(), provider))
		switch {
		case err != nil:
			return LogoutResult{}, fmt.Errorf("log out: %w", err)
		case has:
			stored = append(stored, provider)
		default:
			result.Gone = append(result.Gone, provider)
		}
	}
	if len(stored) == 0 {
		return result, nil
	}
	// Without Yes there is one provider, because only Yes takes every one.
	if !in.Yes {
		yes, err := in.Ask.ConfirmLogout(ctx, harness.Name(), stored[0])
		if err != nil {
			return LogoutResult{}, fmt.Errorf("confirm the logout: %w", err)
		}
		if !yes {
			result.Declined = true
			return result, nil
		}
	}
	// A failure part way returns what was removed before it, so the user is told.
	for _, provider := range stored {
		removed, err := l.Keychain.Delete(ctx, ng.LoginAccount(harness.ID(), provider))
		switch {
		case err != nil:
			return result, fmt.Errorf("log out: %w", err)
		case removed:
			result.Removed = append(result.Removed, provider)
		default:
			result.Gone = append(result.Gone, provider)
		}
	}
	return result, nil
}

func logoutProviders(ctx context.Context, harness ng.Harness, in LogoutInput) ([]string, error) {
	providers := ng.ProviderIDs(harness)
	switch {
	case in.Provider != "":
		return []string{in.Provider}, nil
	case len(providers) == 1 || in.Yes:
		return slices.Clone(providers), nil
	}
	provider, err := pickProvider(ctx, in.Ask, harness)
	if err != nil {
		return nil, err
	}
	return []string{provider}, nil
}
