// Package setup readies this Mac for ng.
package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// A program that hangs, or a Keychain that waits for a password, must not hang setup.
const probeTimeout = 10 * time.Second

// Prober looks for one program this Mac needs. It only looks, and never installs.
type Prober interface {
	Probe(ctx context.Context) (ng.Probe, error)
}

// Config is ng's settings file.
type Config interface {
	ConfigReader
	// WriteDefault reports false when a file was already there, which it leaves alone.
	WriteDefault(ctx context.Context) (written bool, err error)
	// AddHarness adds a harness to the file, and changes no other line.
	AddHarness(ctx context.Context, id string) error
}

// ConfigReader reads ng's settings file.
type ConfigReader interface {
	// Find returns the path it looked at also when it fails.
	Find(ctx context.Context) (ng.ConfigFile, error)
}

// Keychain holds each login under the account ng.LoginAccount names.
type Keychain interface {
	KeychainReader
	Set(ctx context.Context, account string, secret ng.Secret) error
}

// KeychainReader reads the logins stored in the Keychain.
type KeychainReader interface {
	Get(ctx context.Context, account string) (secret ng.Secret, stored bool, err error)
}

// Asker is the person at the terminal, who answers what setup cannot find out by itself.
type Asker interface {
	// ShowFound shows the checklist as setup found it, before anything is asked or changed.
	ShowFound(checks []ng.Check) error
	// PickHarness returns the index in names of the harness the person picked.
	PickHarness(ctx context.Context, names []string) (int, error)
	LoginAsker
}

// Setup reports whether this Mac is ready for ng, and does the part of the work that is ng's own.
type Setup struct {
	Docker    Prober
	Tmux      Prober
	GitHub    Prober
	Config    Config
	Keychain  Keychain
	Harnesses []ng.Harness
}

// Input is how one run of setup was asked for.
type Input struct {
	// Check reports and changes nothing.
	Check bool
	// Ask is who setup asks what it cannot find out by itself. With none, setup asks nothing and leaves those items open.
	Ask Asker
}

// Result is one run of setup.
type Result struct {
	// Found is the checklist as first shown: after ng wrote a missing config file, before anything else changed.
	Found []ng.Check
	// Applied is what this run itself changed.
	Applied []ng.SetupAction
	// Left is the checklist after this run.
	Left   []ng.Check
	Config ng.ConfigFile
}

// Run snapshots this Mac, plans, and unless in.Check is set, applies the plan.
// A failure it can describe becomes an open check, so one run reports everything.
// The error is for a run that was cancelled, or that could not talk to the person it asks.
func (s Setup) Run(ctx context.Context, in Input) (Result, error) {
	found, err := s.snapshot(ctx)
	if err != nil {
		return Result{}, err
	}
	plan := ng.PlanSetup(found)
	result := Result{Found: plan.Checks, Left: plan.Checks, Config: found.Config}
	if in.Check || len(plan.Actions) == 0 {
		return result, nil
	}
	// ng's own fix comes before the checklist, so the list shows it done and not missing.
	if slices.Contains(plan.Actions, ng.WriteDefaultConfig) {
		written, err := s.Config.WriteDefault(ctx)
		switch {
		case ctx.Err() != nil:
			return Result{}, fmt.Errorf("apply: %w", ctx.Err())
		case err != nil:
			found.Config.Problem = fmt.Errorf("apply: %w", err).Error()
		default:
			if err := s.lookAgain(ctx, &found); err != nil {
				return Result{}, err
			}
			if written {
				found.WroteConfig = true
				result.Applied = append(result.Applied, ng.WriteDefaultConfig)
			}
		}
		plan = ng.PlanSetup(found)
		result.Found, result.Left, result.Config = plan.Checks, plan.Checks, found.Config
	}
	if in.Ask != nil {
		if err := in.Ask.ShowFound(plan.Checks); err != nil {
			return Result{}, fmt.Errorf("show the checklist: %w", err)
		}
	}
	// Nothing is left to do, or the config file could not be written and a second look would hide why.
	if len(plan.Actions) == 0 {
		return result, nil
	}

	var (
		picked ng.Harness
		failed []failure
	)
	for _, action := range plan.Actions {
		switch action {
		case ng.WriteDefaultConfig:
			// Written before the checklist; planned again only if the file vanished since.
		case ng.AddHarness:
			if in.Ask == nil {
				continue
			}
			if picked, err = s.pick(ctx, in.Ask); err != nil {
				return Result{}, err
			}
		case ng.Login:
			if in.Ask == nil {
				continue
			}
			var applied []ng.SetupAction
			if applied, failed, err = s.applyLogins(ctx, in.Ask, found.Harnesses, picked); err != nil {
				return Result{}, err
			}
			result.Applied = append(result.Applied, applied...)
		default:
			panic(fmt.Sprintf("setup: no way to apply %q", action))
		}
	}

	// The second look is what makes the result true: it reports what is there, not what was meant.
	if err := s.lookAgain(ctx, &found); err != nil {
		return Result{}, err
	}
	for _, f := range failed {
		if found.Harnesses, err = s.withFailure(ctx, found.Harnesses, f); err != nil {
			return Result{}, err
		}
	}
	result.Config = found.Config
	result.Left = ng.PlanSetup(found).Checks
	return result, nil
}

func (s Setup) snapshot(ctx context.Context) (ng.SetupSnapshot, error) {
	var (
		found ng.SetupSnapshot
		err   error
	)
	if found.Docker, err = probe(ctx, s.Docker); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.Tmux, err = probe(ctx, s.Tmux); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.GitHub, err = probe(ctx, s.GitHub); err != nil {
		return ng.SetupSnapshot{}, err
	}
	for _, h := range s.Harnesses {
		found.Offered = append(found.Offered, h.ID())
	}
	if err := s.lookAgain(ctx, &found); err != nil {
		return ng.SetupSnapshot{}, err
	}
	return found, nil
}

// lookAgain reads the config file and the harnesses it adds into found, the part of the snapshot setup changes.
func (s Setup) lookAgain(ctx context.Context, found *ng.SetupSnapshot) error {
	var err error
	if found.Config, err = s.findConfig(ctx); err != nil {
		return err
	}
	found.Harnesses, err = findHarnesses(ctx, s.Keychain, s.Harnesses, found.Config)
	return err
}

func probe(ctx context.Context, prober Prober) (ng.Probe, error) {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	found, err := prober.Probe(limited)
	switch {
	case ctx.Err() != nil:
		return ng.Probe{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case errors.Is(err, context.DeadlineExceeded):
		return ng.Probe{State: ng.ProbeFailed, Saw: fmt.Sprintf("no answer after %s", probeTimeout)}, nil
	case err != nil:
		return ng.Probe{State: ng.ProbeFailed, Saw: err.Error()}, nil
	default:
		return found, nil
	}
}

// A missing file is an error, not an empty config, because only ng setup creates it.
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

func (s Setup) findConfig(ctx context.Context) (ng.ConfigFile, error) {
	found, err := s.Config.Find(ctx)
	switch {
	case ctx.Err() != nil:
		return ng.ConfigFile{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case err != nil:
		found.Exists = false
		found.Problem = err.Error()
	}
	return found, nil
}

func findHarnesses(ctx context.Context, keychain KeychainReader, harnesses []ng.Harness, config ng.ConfigFile) ([]ng.HarnessFound, error) {
	if config.Problem != "" {
		return nil, nil
	}
	look := &loginLookup{keychain: keychain}
	found := make([]ng.HarnessFound, 0, len(config.Harnesses))
	// A harness the user listed twice is still one harness, with one login.
	for _, id := range config.Harnesses {
		if slices.ContainsFunc(found, func(f ng.HarnessFound) bool { return f.ID == id }) {
			continue
		}
		harness, ok := harnessByID(harnesses, id)
		if !ok {
			found = append(found, ng.HarnessFound{ID: id})
			continue
		}
		one, err := look.harness(ctx, harness)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, nil
}

func findHarness(ctx context.Context, keychain KeychainReader, harness ng.Harness) (ng.HarnessFound, error) {
	look := &loginLookup{keychain: keychain}
	return look.harness(ctx, harness)
}

// loginLookup asks the Keychain for logins until it once gives no answer, then marks the rest unknown without asking.
// A Keychain waiting on a dialog then costs one timeout, not one for each login.
// Each look starts a new one, so a dialog answered in the meantime is asked again.
type loginLookup struct {
	keychain KeychainReader
	// gaveUpBecause is why the Keychain was given up on, and is empty while it answers.
	gaveUpBecause string
}

func (l *loginLookup) harness(ctx context.Context, harness ng.Harness) (ng.HarnessFound, error) {
	found := ng.HarnessFound{ID: harness.ID(), Name: harness.Name()}
	for _, provider := range harness.Providers() {
		login, err := l.login(ctx, harness.ID(), provider)
		if err != nil {
			return ng.HarnessFound{}, err
		}
		found.Logins = append(found.Logins, login)
	}
	return found, nil
}

func (l *loginLookup) login(ctx context.Context, harnessID string, provider ng.Provider) (ng.LoginFound, error) {
	found := ng.LoginFound{Provider: provider.ID}
	if l.gaveUpBecause != "" {
		found.Credential, found.Problem = ng.CredentialUnknown, l.gaveUpBecause
		return found, nil
	}
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	credential, stored, err := l.keychain.Get(limited, ng.LoginAccount(harnessID, provider.ID))
	switch {
	case ctx.Err() != nil:
		return ng.LoginFound{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case errors.Is(err, context.DeadlineExceeded):
		found.Credential, found.Problem = ng.CredentialUnknown, fmt.Sprintf("the Keychain gave no answer after %s", probeTimeout)
		l.gaveUpBecause = found.Problem
	case err != nil:
		found.Credential, found.Problem = ng.CredentialUnknown, err.Error()
	case !stored:
		found.Credential = ng.CredentialMissing
	default:
		found.Credential = ng.CredentialStored
		if err := provider.Check(credential); err != nil {
			found.Credential, found.Problem = ng.CredentialMalformed, err.Error()
		}
	}
	return found, nil
}

func harnessByID(harnesses []ng.Harness, id string) (ng.Harness, bool) {
	for _, h := range harnesses {
		if h.ID() == id {
			return h, true
		}
	}
	return nil, false
}

func (s Setup) pick(ctx context.Context, ask Asker) (ng.Harness, error) {
	if len(s.Harnesses) == 0 {
		return nil, errors.New("pick a harness: ng has none")
	}
	names := make([]string, 0, len(s.Harnesses))
	for _, h := range s.Harnesses {
		names = append(names, h.Name())
	}
	i, err := ask.PickHarness(ctx, names)
	switch {
	case err != nil:
		return nil, fmt.Errorf("pick a harness: %w", err)
	case i < 0 || i >= len(names):
		return nil, fmt.Errorf("pick a harness: %d is not one of the %d offered", i+1, len(names))
	}
	return s.Harnesses[i], nil
}

// failure is why a harness's login, or adding it, did not finish.
type failure struct {
	harness ng.Harness
	why     string
	kind    failureKind
	// seen is what this run already read of the harness, so showing the failure does not wait on the Keychain again.
	seen *ng.HarnessFound
}

type failureKind int

const (
	loginFailed failureKind = iota
	// notAdded is a harness whose login was stored but which the config file could not take.
	notAdded
	// notChecked is a picked harness that was not added, because its login could not be checked.
	notChecked
)

// withFailure marks the harness that failed. A harness picked in this run is not in the config, so it is looked up and appended.
func (s Setup) withFailure(ctx context.Context, found []ng.HarnessFound, f failure) ([]ng.HarnessFound, error) {
	i := slices.IndexFunc(found, func(one ng.HarnessFound) bool { return one.ID == f.harness.ID() })
	if i < 0 && f.seen != nil {
		found, i = append(found, *f.seen), len(found)
	}
	if i < 0 {
		one, err := findHarness(ctx, s.Keychain, f.harness)
		if err != nil {
			return nil, err
		}
		found, i = append(found, one), len(found)
	}
	switch f.kind {
	case loginFailed:
		found[i].Failed = f.why
	case notAdded:
		found[i].NotAdded = f.why
	case notChecked:
		found[i].NotChecked = f.why
	}
	return found, nil
}

// applyLogins logs in to each harness that needs it, then to picked. A login that fails is a failure, not an error.
func (s Setup) applyLogins(ctx context.Context, ask Asker, found []ng.HarnessFound, picked ng.Harness) ([]ng.SetupAction, []failure, error) {
	var (
		applied []ng.SetupAction
		failed  []failure
	)
	loginIfNeeded := func(harness ng.Harness, one ng.HarnessFound) (bool, error) {
		if !ng.NeedsLogin(one) {
			return true, nil
		}
		why, err := s.applyLogin(ctx, ask, harness, one)
		switch {
		case err != nil:
			return false, err
		case why != "":
			failed = append(failed, failure{harness: harness, why: why})
			return false, nil
		}
		applied = append(applied, ng.Login)
		return true, nil
	}
	for _, one := range found {
		harness, known := harnessByID(s.Harnesses, one.ID)
		if !known {
			continue
		}
		if _, err := loginIfNeeded(harness, one); err != nil {
			return nil, nil, err
		}
	}
	if picked == nil {
		return applied, failed, nil
	}
	// A login stored by an earlier run, whose harness the config file could not take, is used again.
	one, err := findHarness(ctx, s.Keychain, picked)
	if err != nil {
		return nil, nil, err
	}
	// A login that could not be checked may be stored after all, so neither a login nor the add is safe to run.
	if unknown := ng.Unchecked(one); unknown != nil {
		return applied, append(failed, failure{harness: picked, why: unknown.Problem, kind: notChecked, seen: &one}), nil
	}
	loggedIn, err := loginIfNeeded(picked, one)
	if err != nil || !loggedIn {
		return applied, failed, err
	}
	// The harness is added only once its login is stored, so a run cut short leaves it unadded and the next run asks again.
	err = s.Config.AddHarness(ctx, picked.ID())
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("apply: %w", ctx.Err())
	case err != nil:
		failed = append(failed, failure{harness: picked, why: fmt.Errorf("add a harness: %w", err).Error(), kind: notAdded})
	default:
		applied = append(applied, ng.AddHarness)
	}
	return applied, failed, nil
}

// applyLogin returns why the login failed, and an error only when the run must end.
func (s Setup) applyLogin(ctx context.Context, ask Asker, harness ng.Harness, found ng.HarnessFound) (string, error) {
	provider, ok := ng.LoginProvider(found)
	if !ok {
		var err error
		if provider, err = pickProvider(ctx, ask, harness); err != nil {
			return "", err
		}
	}
	err := login(ctx, s.Keychain, ask, harness, provider)
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("apply: %w", ctx.Err())
	// The person gave up at a prompt, which ends the run as Ctrl-C does anywhere else.
	case errors.Is(err, context.Canceled):
		return "", err
	case err != nil:
		return err.Error(), nil
	}
	return "", nil
}

type providerPicker interface {
	PickProvider(ctx context.Context, harness string, providers []string) (int, error)
}

func pickProvider(ctx context.Context, ask providerPicker, harness ng.Harness) (string, error) {
	providers := ng.ProviderIDs(harness)
	i, err := ask.PickProvider(ctx, harness.Name(), providers)
	switch {
	case err != nil:
		return "", fmt.Errorf("pick a provider: %w", err)
	case i < 0 || i >= len(providers):
		return "", fmt.Errorf("pick a provider: %d is not one of the %d offered", i+1, len(providers))
	}
	return providers[i], nil
}

// credentialStore is the one part of the Keychain a login writes to.
type credentialStore interface {
	Set(ctx context.Context, account string, secret ng.Secret) error
}

// TokenRequest is what the person is shown when a login needs its token.
type TokenRequest struct {
	Harness    string
	Provider   string
	Directions string
	// Problem is why the last token was refused, and is empty the first time.
	Problem string
}

// RefusedTokenError means the person's answer cannot be a token, so they are asked again, told Why.
type RefusedTokenError struct {
	Why string
}

func (e RefusedTokenError) Error() string { return e.Why }

type tokenAsker interface {
	// AskToken returns context.Canceled when the person gives up, ctx's error when ctx ends, and a RefusedTokenError for an answer that cannot be a token.
	AskToken(ctx context.Context, req TokenRequest) (ng.Secret, error)
}

// login asks for the token until one has the harness's shape, then stores it, so a login given up leaves the stored one as it was.
// providerID always comes from harness's own list, because every caller checks or picks it first.
func login(ctx context.Context, keychain credentialStore, ask tokenAsker, harness ng.Harness, providerID string) error {
	provider, found := ng.FindProvider(harness, providerID)
	if !found {
		panic(fmt.Sprintf("log in: %s has no provider %q", harness.Name(), providerID))
	}
	req := TokenRequest{Harness: harness.Name(), Provider: providerID, Directions: provider.Directions}
	for {
		token, err := ask.AskToken(ctx, req)
		var refused RefusedTokenError
		switch {
		case errors.As(err, &refused):
			req.Problem = refused.Why
			continue
		case err != nil:
			return fmt.Errorf("log in: %w", err)
		}
		if err := provider.Check(token); err != nil {
			req.Problem = err.Error()
			continue
		}
		if err := keychain.Set(ctx, ng.LoginAccount(harness.ID(), providerID), token); err != nil {
			// A store killed by Ctrl-C fails with its own error, which must still read as a cancel.
			return fmt.Errorf("log in: %w", errors.Join(ctx.Err(), err))
		}
		return nil
	}
}
