// Package setuptest holds fakes of the settings file, the kind files, the Keychain, a harness, a prober, and ng's releases and binary, for tests of setup and of the commands that run it.
package setuptest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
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

// Releases is where ng is released, holding one release, the newest, tagged Newest, with Files by name.
type Releases struct {
	Newest string
	Files  map[string][]byte
	// LatestErr fails every look for the newest release, and DownloadErr every download.
	LatestErr   error
	DownloadErr error
	// Downloaded is each file downloaded, as tag/file, in order.
	Downloaded []string
}

// Release is a release tagged tag whose binary is binary, with the checksums file scripts/deploy writes for it.
func Release(tag string, binary []byte) *Releases {
	sum := sha256.Sum256(binary)
	return &Releases{Newest: tag, Files: map[string][]byte{
		ng.ReleaseBinary:    binary,
		ng.ReleaseChecksums: []byte(hex.EncodeToString(sum[:]) + "  " + ng.ReleaseBinary + "\n"),
	}}
}

// Latest returns Newest, unless LatestErr says it cannot.
func (r *Releases) Latest(context.Context) (string, error) {
	return r.Newest, r.LatestErr
}

// Download returns file of the release of version, unless DownloadErr says it cannot or no such file is there.
func (r *Releases) Download(_ context.Context, version ng.Version, file string) ([]byte, error) {
	tag := version.String()
	if r.DownloadErr != nil {
		return nil, r.DownloadErr
	}
	content, ok := r.Files[file]
	if tag != r.Newest || !ok {
		return nil, errors.New("download " + tag + "/" + file + ": 404 Not Found")
	}
	r.Downloaded = append(r.Downloaded, tag+"/"+file)
	return content, nil
}

// BinaryPath is where the tests' ng is installed.
const BinaryPath = "/usr/local/bin/ng"

// ReadOnly is the error staging beside BinaryPath fails with in a folder ng cannot write to.
func ReadOnly() error {
	return &fs.PathError{Op: "open", Path: stagedBeside(BinaryPath), Err: fs.ErrPermission}
}

// stagedBeside is where Stage puts a program beside path, named as install.Binary names it.
func stagedBeside(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".update-1")
}

// Binary is ng installed at BinaryPath as Installed. A staged program says Says for ng version, unless RunErr says it does not run.
type Binary struct {
	Installed []byte
	Says      string
	RunErr    error
	// Hangs keeps a staged program running until it is stopped.
	Hangs bool
	// PathErr fails finding the ng that runs.
	PathErr error
	// StageErr fails Stage, ReplaceErr fails Replace, and DiscardErr fails Discard.
	StageErr   error
	ReplaceErr error
	DiscardErr error
	// Staged is what is staged and not yet moved or discarded, by path.
	Staged map[string][]byte
}

// Path returns BinaryPath, unless PathErr says it cannot.
func (b *Binary) Path(context.Context) (string, error) {
	if b.PathErr != nil {
		return "", b.PathErr
	}
	return BinaryPath, nil
}

// Stage writes content beside path, as install.Binary names it, unless StageErr says it cannot.
func (b *Binary) Stage(_ context.Context, path string, content []byte) (string, error) {
	if b.StageErr != nil {
		return "", b.StageErr
	}
	if b.Staged == nil {
		b.Staged = map[string][]byte{}
	}
	staged := stagedBeside(path)
	b.Staged[staged] = content
	return staged, nil
}

// Version returns Says for a staged program, unless RunErr says it does not run.
func (b *Binary) Version(ctx context.Context, path string) (string, error) {
	if _, ok := b.Staged[path]; !ok {
		return "", errors.New(path + " is not staged")
	}
	if b.Hangs {
		<-ctx.Done()
		return "", errors.New("signal: killed")
	}
	return b.Says, b.RunErr
}

// Replace moves staged over path, unless ReplaceErr says it cannot.
func (b *Binary) Replace(_ context.Context, staged, path string) error {
	content, ok := b.Staged[staged]
	switch {
	case b.ReplaceErr != nil:
		return b.ReplaceErr
	case !ok || path != BinaryPath:
		return errors.New("move " + staged + " over " + path + ": not staged")
	}
	b.Installed = content
	delete(b.Staged, staged)
	return nil
}

// Discard removes staged, unless DiscardErr says it cannot.
func (b *Binary) Discard(_ context.Context, staged string) error {
	if b.DiscardErr != nil {
		return b.DiscardErr
	}
	delete(b.Staged, staged)
	return nil
}

// LaunchAgent is the one the release of ng at /usr/local/bin/ng wants.
func LaunchAgent() ng.LaunchAgent {
	where := ng.LaunchAgents{Dir: "/home/dev/Library/LaunchAgents", Logs: "/home/dev/.local/state/ng/logs", UID: 501}
	return where.For(ng.ReleaseHub, BinaryPath, "/usr/bin")
}

// Layouts is the state file the screen's sizes are saved in, holding Saved.
type Layouts struct {
	Saved ng.ScreenLayout
	// ReadErr fails every read, and SaveErr every save.
	ReadErr error
	SaveErr error
}

// ScreenLayout returns Saved, unless ReadErr says it cannot.
func (l *Layouts) ScreenLayout(context.Context) (ng.ScreenLayout, error) {
	return l.Saved, l.ReadErr
}

// SaveScreenLayout keeps layout as Saved, unless SaveErr says it cannot.
func (l *Layouts) SaveScreenLayout(_ context.Context, layout ng.ScreenLayout) error {
	if l.SaveErr != nil {
		return l.SaveErr
	}
	l.Saved = layout
	return nil
}
