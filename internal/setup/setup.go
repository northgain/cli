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
	configFinder
	// WriteDefault reports false when a file was already there, which it leaves alone.
	WriteDefault(ctx context.Context) (written bool, err error)
	// AddHarness adds a harness to the file, also as the default when asDefault is set, in one write, and changes no other line.
	AddHarness(ctx context.Context, id string, asDefault bool) error
	// RemoveHarness takes every copy of a harness out of the file, and changes no other line.
	RemoveHarness(ctx context.Context, id string) error
	// SetDefaultHarness names the default harness in the file, or none when id is empty, and changes no other line.
	SetDefaultHarness(ctx context.Context, id string) error
}

// Shipped is one folder of the files ng ships for the user to edit, such as the agent kinds' or the trackers', as they are on this Mac.
type Shipped interface {
	Find(ctx context.Context) ([]ng.ShippedFile, error)
	// Apply does what the file's Action says: it writes a missing file, replaces one an older ng wrote, or removes one ng ships no more.
	// It reports false when it left the file alone.
	Apply(ctx context.Context, name string) (changed bool, err error)
}

// Keychain holds each login under the account ng.LoginAccount names.
type Keychain interface {
	Get(ctx context.Context, account string) (secret ng.Secret, stored bool, err error)
	Set(ctx context.Context, account string, secret ng.Secret) error
	// Has looks without reading the secret.
	Has(ctx context.Context, account string) (bool, error)
	// Delete reports false when there was nothing to remove.
	Delete(ctx context.Context, account string) (removed bool, err error)
}

// Machine is what every harness use case works on: ng's settings file, the Keychain, and the harnesses ng has.
type Machine struct {
	Config    Config
	Keychain  Keychain
	Harnesses []ng.Harness
}

// Setup reports whether this Mac is ready for ng, and does the part of the work that is ng's own.
type Setup struct {
	Machine
	// Mirrors is where setup makes a listed repo's missing mirror.
	Mirrors Mirrors
	// Kinds is the kind files an older ng wrote.
	Kinds  Shipped
	Docker Prober
	GitHub Prober
	// KeepRunning is what keeps ng run going.
	KeepRunning KeepRunning
}

// Input is how one run of setup was asked for.
type Input struct {
	// Check reports and changes nothing.
	Check bool
}

// Result is one run of setup.
type Result struct {
	// Applied is what this run itself changed.
	Applied []ng.SetupAction
	// Checks is the checklist after this run.
	Checks []ng.Check
	Config ng.ConfigFile
}

// Run writes a missing config file, removes the kind files an older ng wrote, makes each missing mirror and has launchd keep ng run going unless in.Check is set, and only reports the rest,
// harnesses included, since they are optional.
// A failure it can describe becomes a check, so one run reports everything; the error is for a run that was cancelled.
func (s Setup) Run(ctx context.Context, in Input) (Result, error) {
	found, err := s.snapshot(ctx)
	if err != nil {
		return Result{}, err
	}
	plan := ng.PlanSetup(found)
	result := Result{Checks: plan.Checks, Config: found.Config}
	if in.Check || len(plan.Actions) == 0 {
		return result, nil
	}
	done := applied{
		kindFiles: map[string]ng.ShippedAction{}, kindProblems: map[string]string{},
		mirrored: map[string]bool{}, mirrorProblems: map[string]string{},
	}
	if slices.Contains(plan.Actions, ng.WriteDefaultConfig) {
		if done.wroteConfig, err = s.Config.WriteDefault(ctx); err != nil {
			done.configProblem = fmt.Errorf("apply: %w", err).Error()
		}
		if done.wroteConfig {
			result.Applied = append(result.Applied, ng.WriteDefaultConfig)
		}
	}
	for _, file := range found.KindFiles {
		action, _ := file.Action()
		if action != ng.ShippedRemove {
			continue
		}
		removed, err := s.Kinds.Apply(ctx, file.Name)
		switch {
		case err != nil:
			done.kindProblems[file.Name] = fmt.Errorf("apply: %w", err).Error()
		case removed:
			done.kindFiles[file.Name] = action
			result.Applied = append(result.Applied, ng.RemoveKindFile)
		}
	}
	for _, repo := range found.Repos {
		if _, needed := repo.Action(); !needed {
			continue
		}
		_, made, err := s.Mirrors.mirror(ctx, repo.Repo)
		if err != nil {
			done.mirrorProblems[repo.Repo.Name] = fmt.Errorf("apply: %w", err).Error()
			continue
		}
		if !made {
			continue
		}
		done.mirrored[repo.Repo.Name] = true
		result.Applied = append(result.Applied, ng.MakeMirror)
	}
	if action, needed := found.LaunchAgent.Action(found.LaunchAgentFound); needed {
		if err := s.KeepRunning.apply(ctx, action); err != nil {
			done.launchAgentProblem = ng.Printable(err.Error())
		} else {
			done.launchAgent = action
			result.Applied = append(result.Applied, action)
		}
	}
	if ctx.Err() != nil {
		return Result{}, fmt.Errorf("apply: %w", ctx.Err())
	}
	if err := s.lookAgain(ctx, &found); err != nil {
		return Result{}, err
	}
	done.mark(&found)
	plan = ng.PlanSetup(found)
	result.Checks, result.Config = plan.Checks, found.Config
	return result, nil
}

// applied is what one run changed, and what it could not, kept until the second look so the checklist can say both.
type applied struct {
	wroteConfig   bool
	configProblem string
	// kindFiles and kindProblems are keyed by the kind file's name.
	kindFiles    map[string]ng.ShippedAction
	kindProblems map[string]string
	// mirrored and mirrorProblems are keyed by the repo's name.
	mirrored       map[string]bool
	mirrorProblems map[string]string
	// launchAgent is empty when the LaunchAgent was left as it was.
	launchAgent        ng.SetupAction
	launchAgentProblem string
}

// mark writes what the run did, and could not do, into the second look, so each check says it.
func (a applied) mark(found *ng.SetupSnapshot) {
	if a.configProblem != "" {
		found.Config.Problem = a.configProblem
	}
	found.WroteConfig = a.wroteConfig
	found.WroteLaunchAgent = a.launchAgent == ng.InstallLaunchAgent
	found.LaunchAgentFound.Failed = a.launchAgentProblem
	for i, file := range found.KindFiles {
		if problem := a.kindProblems[file.Name]; problem != "" {
			found.KindFiles[i].Problem = problem
		}
		found.KindFiles[i].Applied = a.kindFiles[file.Name]
	}
	for i, repo := range found.Repos {
		found.Repos[i].Mirrored = a.mirrored[repo.Repo.Name]
		found.Repos[i].MirrorFailed = a.mirrorProblems[repo.Repo.Name]
	}
}

func (s Setup) snapshot(ctx context.Context) (ng.SetupSnapshot, error) {
	var (
		found ng.SetupSnapshot
		err   error
	)
	if found.Docker, err = probe(ctx, s.Docker); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.GitHub, err = probe(ctx, s.GitHub); err != nil {
		return ng.SetupSnapshot{}, err
	}
	found.Offered = ng.HarnessIDs(s.Harnesses)
	if err := s.lookAgain(ctx, &found); err != nil {
		return ng.SetupSnapshot{}, err
	}
	return found, nil
}

// lookAgain reads the config file, the harnesses it adds, the mirrors of the repos it lists, the kind files and the LaunchAgent into found,
// the part of the snapshot setup changes.
func (s Setup) lookAgain(ctx context.Context, found *ng.SetupSnapshot) error {
	var err error
	if found.Config, err = s.findConfig(ctx); err != nil {
		return err
	}
	if found.Harnesses, err = findHarnesses(ctx, s.Keychain, s.Harnesses, found.Config); err != nil {
		return err
	}
	if found.Repos, err = s.Mirrors.findRepos(ctx, found.Config); err != nil {
		return err
	}
	found.LaunchAgent = s.KeepRunning.LaunchAgent
	if found.LaunchAgentFound, err = s.KeepRunning.find(ctx); err != nil {
		return err
	}
	found.KindFiles, err = s.Kinds.Find(ctx)
	found.KindsProblem = ""
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("snapshot: %w", ctx.Err())
	case err != nil:
		found.KindFiles, found.KindsProblem = nil, err.Error()
	}
	return nil
}

func probe(ctx context.Context, prober Prober) (ng.Probe, error) {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	found, err := prober.Probe(limited)
	if ctx.Err() != nil {
		return ng.Probe{}, fmt.Errorf("snapshot: %w", ctx.Err())
	}
	return ng.ProbeOf(found, err, probeTimeout), nil
}

// configFinder is the one method of the settings file that reading it needs.
type configFinder interface {
	// Find returns the path it looked at also when it fails.
	Find(ctx context.Context) (ng.ConfigFile, error)
}

// A missing file is an error, not an empty config, because only ng setup creates it.
func readConfig(ctx context.Context, settings configFinder) (ng.ConfigFile, error) {
	config, err := settings.Find(ctx)
	if err != nil {
		return ng.ConfigFile{}, fmt.Errorf("read config: %w", err)
	}
	if err := config.Require(); err != nil {
		return ng.ConfigFile{}, err //nolint:wrapcheck // it already says what to run
	}
	return config, nil
}

// makeDefault names the harness id as the default in the settings file, unless config says it is that already.
func makeDefault(ctx context.Context, settings Config, config ng.ConfigFile, id string) (changed bool, err error) {
	if config.DefaultHarness == id {
		return false, nil
	}
	if err := settings.SetDefaultHarness(ctx, id); err != nil {
		return false, fmt.Errorf("make it the default harness: %w", err)
	}
	return true, nil
}

// readAdded reads the config file, and every harness it adds, each once, since a harness listed twice is still one harness.
func readAdded(ctx context.Context, settings Config) (ng.ConfigFile, []string, error) {
	config, err := readConfig(ctx, settings)
	if err != nil {
		return ng.ConfigFile{}, nil, err
	}
	return config, unique(config.Harnesses), nil
}

func unique(ids []string) []string {
	var seen []string
	for _, id := range ids {
		if !slices.Contains(seen, id) {
			seen = append(seen, id)
		}
	}
	return seen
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

func findHarnesses(ctx context.Context, keychain Keychain, harnesses []ng.Harness, config ng.ConfigFile) ([]ng.HarnessFound, error) {
	if config.Problem != "" {
		return nil, nil
	}
	look := &loginLookup{keychain: keychain}
	ids := unique(config.Harnesses)
	found := make([]ng.HarnessFound, 0, len(ids))
	for _, id := range ids {
		harness, ok := ng.FindHarness(harnesses, id)
		if !ok {
			found = append(found, ng.HarnessFound{ID: id, Default: id == config.DefaultHarness})
			continue
		}
		one, err := look.harness(ctx, harness)
		if err != nil {
			return nil, err
		}
		one.Default = id == config.DefaultHarness
		found = append(found, one)
	}
	return found, nil
}

func findLogins(ctx context.Context, keychain Keychain, harness ng.Harness) (ng.HarnessFound, error) {
	look := &loginLookup{keychain: keychain}
	return look.harness(ctx, harness)
}

// loginLookup stops asking a Keychain that once gives no answer, so one waiting on a dialog costs one timeout, not one per login.
// Each look starts a new one, so a dialog answered in the meantime is asked again.
type loginLookup struct {
	keychain Keychain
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
	default:
		found = ng.JudgeLogin(provider, credential, stored)
	}
	return found, nil
}

// ProviderQuestion asks which of a harness's providers a login or a logout is for.
type ProviderQuestion struct {
	// Harness is the harness's name, as the user is shown it.
	Harness   string
	Providers []string
	// Remove means the pick is a login to remove, not one to log in with.
	Remove bool
}

type providerPicker interface {
	// PickProvider returns the index in q.Providers of the one the person picked.
	PickProvider(ctx context.Context, q ProviderQuestion) (int, error)
}

// pickProvider is the provider given, else the harness's only one, else the one the person picks.
func pickProvider(ctx context.Context, ask providerPicker, harness ng.Harness, given string, remove bool) (string, error) {
	providers := ng.ProviderIDs(harness)
	switch {
	case given != "":
		return given, nil
	case len(providers) == 1:
		return providers[0], nil
	}
	i, err := ask.PickProvider(ctx, ProviderQuestion{Harness: harness.Name(), Providers: providers, Remove: remove})
	if err == nil {
		err = offered(i, len(providers))
	}
	if err != nil {
		return "", fmt.Errorf("pick a provider: %w", err)
	}
	return providers[i], nil
}

// offered refuses an index that is not one of the n choices the person was shown.
func offered(i, n int) error {
	if i < 0 || i >= n {
		return fmt.Errorf("%d is not one of the %d offered", i+1, n)
	}
	return nil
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
func login(ctx context.Context, keychain Keychain, ask tokenAsker, harness ng.Harness, providerID string) error {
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
