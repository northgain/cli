// Package setuptest holds fakes of the settings file and the Keychain, for tests of setup and of the commands that run it.
package setuptest

import (
	"context"
	"errors"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// Config is a settings file at /home/dev/.config/ng/config.toml that adds Harnesses once it Exists.
type Config struct {
	Exists    bool
	Harnesses []string
	// AppearsBeforeWrite stands for another run writing the file after the snapshot.
	AppearsBeforeWrite bool
	Writes             int
	FindErr            error
	WriteErr           error
	AddErr             error
	RemoveErr          error
}

// Find returns the file, and its harnesses only once it exists.
func (f *Config) Find(context.Context) (ng.ConfigFile, error) {
	found := ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.Exists}
	if f.Exists {
		found.Harnesses = slices.Clone(f.Harnesses)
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

// AddHarness appends id, unless AddErr says it cannot.
func (f *Config) AddHarness(_ context.Context, id string) error {
	if f.AddErr != nil {
		return f.AddErr
	}
	f.Harnesses = append(f.Harnesses, id)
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
