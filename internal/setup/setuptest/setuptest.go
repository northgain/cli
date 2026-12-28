// Package setuptest holds fakes of the settings file, the kind files, the Keychain, a harness and a prober, for tests of setup and of the commands that run it.
package setuptest

import (
	"context"
	"errors"
	"io"
	"slices"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Config is a settings file at /home/dev/.config/ng/config.toml that adds Harnesses, names DefaultHarness, and lists Repos, once it Exists.
type Config struct {
	Exists         bool
	Harnesses      []string
	DefaultHarness string
	// Repos holds the address of each listed repo.
	Repos []string
	// AppearsBeforeWrite stands for another run writing the file after the snapshot.
	AppearsBeforeWrite bool
	Writes             int
	FindErr            error
	WriteErr           error
	AddErr             error
	RemoveErr          error
	SetDefaultErr      error
	AddRepoErr         error
}

// Find returns the file, and its harnesses only once it exists.
func (f *Config) Find(context.Context) (ng.ConfigFile, error) {
	found := ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.Exists}
	if f.Exists {
		found.Harnesses, found.DefaultHarness = slices.Clone(f.Harnesses), f.DefaultHarness
		for _, url := range f.Repos {
			found.Repos = append(found.Repos, ngtest.Repo(url))
		}
	}
	return found, f.FindErr
}

// AddRepo appends url, unless AddRepoErr says it cannot. Unlike the real file, it lists a repo again when asked to.
func (f *Config) AddRepo(_ context.Context, url string) error {
	if f.AddRepoErr != nil {
		return f.AddRepoErr
	}
	f.Repos = append(f.Repos, url)
	return nil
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

// Shipped is one folder of the files ng ships, in Files, each of which a write brings to ng.ShippedCurrent.
type Shipped struct {
	Files []ng.ShippedFile
	// FindErr is returned by every Find, or by those after the first FindErrAfter of them when FindErrAfter is above zero.
	FindErr      error
	FindErrAfter int
	finds        int
	// ApplyErr is returned by the Apply of the file FailApply.
	ApplyErr  error
	FailApply string
	Applies   int
}

// Find returns Files as they stand.
func (f *Shipped) Find(context.Context) ([]ng.ShippedFile, error) {
	f.finds++
	if f.FindErr != nil && f.finds > f.FindErrAfter {
		return nil, f.FindErr
	}
	return slices.Clone(f.Files), nil
}

// Apply makes a missing or outdated file current, removes an outdated one ng no longer ships, and leaves any other alone.
func (f *Shipped) Apply(_ context.Context, name string) (bool, error) {
	if name == f.FailApply {
		return false, f.ApplyErr
	}
	for i, file := range f.Files {
		if action, needed := file.Action(); file.Name == name && needed {
			f.Files[i].State = ng.ShippedCurrent
			if action == ng.ShippedRemove {
				f.Files[i].State = ng.ShippedMissing
			}
			f.Applies++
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

// Prober answers every probe with Found and Err.
type Prober struct {
	Found ng.Probe
	Err   error
}

// Probe returns Found and Err.
func (p Prober) Probe(context.Context) (ng.Probe, error) { return p.Found, p.Err }

// MirrorsDir is where the tests keep the mirrors.
const MirrorsDir = "/home/dev/.cache/ng/repos"

// Git holds a mirror for each directory in Origins, made from the address it maps to, or something that is no mirror when that is empty.
type Git struct {
	Origins map[string]string
	// OriginErr is returned by every MirrorOrigin.
	OriginErr error
	MirrorErr error
	FetchErr  error
	// LockErr is what taking a mirror's lock fails with. Held is the repo whose lock is held now, and FetchedHeld the repo held at each fetch, empty for none.
	// WhileWaiting runs once as a lock is taken, standing for another ng that held it first.
	WhileWaiting func()
	LockErr      error
	Held         string
	FetchedHeld  []string
	// MirroredHeld is the repo held at each mirror made.
	MirroredHeld []string
	// Mirrored and Fetched are the directories each was asked of, in order.
	Mirrored []string
	Fetched  []string
}

// MirrorOrigin returns the address of the mirror at dir.
func (g *Git) MirrorOrigin(_ context.Context, dir string) (string, bool, error) {
	if g.OriginErr != nil {
		return "", false, g.OriginErr
	}
	origin, occupied := g.Origins[dir]
	return origin, occupied, nil
}

// Mirror makes a mirror of repo at dir, unless MirrorErr says it cannot.
func (g *Git) Mirror(_ context.Context, repo, dir string) error {
	if g.MirrorErr != nil {
		return g.MirrorErr
	}
	if g.Origins == nil {
		g.Origins = map[string]string{}
	}
	g.Origins[dir] = repo
	g.Mirrored = append(g.Mirrored, dir)
	g.MirroredHeld = append(g.MirroredHeld, g.Held)
	return nil
}

// TakeMirror takes the lock of repo, unless LockErr says it cannot.
func (g *Git) TakeMirror(_ context.Context, repo ng.Repo) (io.Closer, error) {
	if g.LockErr != nil {
		return nil, g.LockErr
	}
	if g.WhileWaiting != nil {
		g.WhileWaiting()
		g.WhileWaiting = nil
	}
	g.Held = repo.Name
	return ngtest.Closer(func() { g.Held = "" }), nil
}

// Fetch brings the mirror at dir up to date, unless FetchErr says it cannot.
func (g *Git) Fetch(_ context.Context, dir string) error {
	if g.FetchErr != nil {
		return g.FetchErr
	}
	g.Fetched = append(g.Fetched, dir)
	g.FetchedHeld = append(g.FetchedHeld, g.Held)
	return nil
}
