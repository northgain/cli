// Package setuptest holds fakes of the settings file, the kind files, the Keychain, a harness and a prober, for tests of setup and of the commands that run it.
package setuptest

import (
	"context"
	"errors"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// Config is a settings file at /home/dev/.config/ng/config.toml that adds Harnesses, and names DefaultHarness, once it Exists.
type Config struct {
	Exists         bool
	Harnesses      []string
	DefaultHarness string
	// AppearsBeforeWrite stands for another run writing the file after the snapshot.
	AppearsBeforeWrite bool
	Writes             int
	FindErr            error
	WriteErr           error
	AddErr             error
	RemoveErr          error
	SetDefaultErr      error
}

// Find returns the file, and its harnesses only once it exists.
func (f *Config) Find(context.Context) (ng.ConfigFile, error) {
	found := ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.Exists}
	if f.Exists {
		found.Harnesses, found.DefaultHarness = slices.Clone(f.Harnesses), f.DefaultHarness
	}
	return found, f.FindErr
}

// WriteDefault makes the file exist, unless WriteErr says it cannot.
func (f *Config) WriteDefault(context.Context) (bool, error) {
	switch {
	case f.WriteErr != nil:
		return false, f.WriteErr
	case f.AppearsBeforeWrite:
		f.Exists = true
		return false, nil
	}
	f.Writes++
	f.Exists = true
	return true, nil
}

// AddHarness appends id, and names it the default when asDefault is set, unless AddErr says it cannot.
func (f *Config) AddHarness(_ context.Context, id string, asDefault bool) error {
	if f.AddErr != nil {
		return f.AddErr
	}
	f.Harnesses = append(f.Harnesses, id)
	if asDefault {
		f.DefaultHarness = id
	}
	return nil
}

// RemoveHarness takes out every copy of id, unless RemoveErr says it cannot.
func (f *Config) RemoveHarness(_ context.Context, id string) error {
	if f.RemoveErr != nil {
		return f.RemoveErr
	}
	f.Harnesses = slices.DeleteFunc(f.Harnesses, func(listed string) bool { return listed == id })
	return nil
}

// SetDefaultHarness names id as the default, unless SetDefaultErr says it cannot.
func (f *Config) SetDefaultHarness(_ context.Context, id string) error {
	if f.SetDefaultErr != nil {
		return f.SetDefaultErr
	}
	f.DefaultHarness = id
	return nil
}

// Kinds is the kind files in Files, each of which a write brings to ng.KindFileCurrent.
type Kinds struct {
	Files []ng.KindFile
	// FindErr is returned by every KindFiles, or by those after the first FindErrAfter of them when FindErrAfter is above zero.
	FindErr      error
	FindErrAfter int
	finds        int
	// WriteErr is returned by the WriteKindFile of the file FailWrite.
	WriteErr  error
	FailWrite string
	Writes    int
}

// KindFiles returns Files as they stand.
func (f *Kinds) KindFiles(context.Context) ([]ng.KindFile, error) {
	f.finds++
	if f.FindErr != nil && f.finds > f.FindErrAfter {
		return nil, f.FindErr
	}
	return slices.Clone(f.Files), nil
}

// WriteKindFile makes a missing or outdated file current, and leaves any other alone.
func (f *Kinds) WriteKindFile(_ context.Context, name string) (bool, error) {
	if name == f.FailWrite {
		return false, f.WriteErr
	}
	for i, file := range f.Files {
		if _, needed := file.Action(); file.Name == name && needed {
			f.Files[i].State = ng.KindFileCurrent
			f.Writes++
			return true, nil
		}
	}
	return false, nil
}

// Keychain holds Stored logins by account.
type Keychain struct {
	Stored map[string]string
	// GetErr is returned by every Get, or by the first GetErrFor of them when GetErrFor is above zero.
	GetErr    error
	GetErrFor int
	// Locked makes every Get fail as a locked Keychain does, naming the account.
	Locked bool
	// SetErr is returned by Set of the account FailSet, or of every account when FailSet is empty.
	SetErr  error
	FailSet string
	HasErr  error
	// FailDelete is an account whose Delete fails with DeleteErr, or with a locked Keychain's error when DeleteErr is nil.
	FailDelete string
	DeleteErr  error
	// MissOnDelete makes Delete find nothing, as when another process removed it first.
	MissOnDelete bool
	Gets         int
}

func lockedError(verb, account string) error {
	return errors.New("keychain: " + verb + " " + account + ": locked")
}

// Get returns the stored login, unless the Keychain is Locked or GetErr says it cannot.
func (f *Keychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	f.Gets++
	if f.Locked {
		return ng.Secret{}, false, lockedError("get", account)
	}
	if f.GetErr != nil && (f.GetErrFor == 0 || f.Gets <= f.GetErrFor) {
		return ng.Secret{}, false, f.GetErr
	}
	value, ok := f.Stored[account]
	return ng.NewSecret(value), ok, nil
}

// Set stores the login, unless SetErr says it cannot.
func (f *Keychain) Set(_ context.Context, account string, secret ng.Secret) error {
	if f.SetErr != nil && (f.FailSet == "" || f.FailSet == account) {
		return f.SetErr
	}
	if f.Stored == nil {
		f.Stored = map[string]string{}
	}
	f.Stored[account] = secret.Reveal()
	return nil
}

// Has reports whether a login is stored.
func (f *Keychain) Has(_ context.Context, account string) (bool, error) {
	_, ok := f.Stored[account]
	return ok, f.HasErr
}

// Delete removes the login and reports whether one was there.
func (f *Keychain) Delete(_ context.Context, account string) (bool, error) {
	switch {
	case account == f.FailDelete && f.DeleteErr != nil:
		return false, f.DeleteErr
	case account == f.FailDelete:
		return false, lockedError("delete", account)
	case f.MissOnDelete:
		return false, nil
	}
	_, ok := f.Stored[account]
	delete(f.Stored, account)
	return ok, nil
}

// Harness is a harness whose providers take a token that starts with "tok-".
// It is "fake" unless HarnessID says otherwise, is named "Harness <id>", and has the one provider "acme" unless ProviderIDs says otherwise.
type Harness struct {
	HarnessID   string
	ProviderIDs []string
}

// ID is HarnessID, or "fake" when it is empty.
func (h Harness) ID() string {
	if h.HarnessID == "" {
		return "fake"
	}
	return h.HarnessID
}

// Name is "Harness " followed by the ID.
func (h Harness) Name() string { return "Harness " + h.ID() }

// Providers are the providers in ProviderIDs, or "acme" alone.
func (h Harness) Providers() []ng.Provider {
	ids := h.ProviderIDs
	if ids == nil {
		ids = []string{"acme"}
	}
	providers := make([]ng.Provider, 0, len(ids))
	for _, id := range ids {
		providers = append(providers, ng.Provider{
			ID: id, Directions: "Make a " + id + " token.\n", Credential: "a fake token", Prefix: "tok-",
		})
	}
	return providers
}

// Install is no Dockerfile lines: the fake is never built into an image.
func (Harness) Install() string { return "" }

// Launch is the command "fake", with the model after it.
func (Harness) Launch(input ng.LaunchInput) ng.Launch {
	command := []string{"fake"}
	if input.Model != "" {
		command = append(command, input.Model)
	}
	return ng.Launch{Dir: input.Dir, Start: command, Resume: command}
}

// Prober answers every probe with Found and Err.
type Prober struct {
	Found ng.Probe
	Err   error
}

// Probe returns Found and Err.
func (p Prober) Probe(context.Context) (ng.Probe, error) { return p.Found, p.Err }
