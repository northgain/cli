// Package setup readies this Mac for ng.
package setup

import (
	"context"
	"errors"
	"fmt"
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
	// Find returns the path it looked at also when it fails.
	Find(ctx context.Context) (ng.ConfigFile, error)
	// WriteDefault reports false when a file was already there, which it leaves alone.
	WriteDefault(ctx context.Context) (written bool, err error)
	// SetHarness sets the harness the file picks, and changes no other line.
	SetHarness(ctx context.Context, id string) error
}

// Keychain holds each harness's credential under the harness's ID.
type Keychain interface {
	Get(ctx context.Context, account string) (secret ng.Secret, stored bool, err error)
	Set(ctx context.Context, account string, secret ng.Secret) error
}

// Asker is the person at the terminal, who answers what setup cannot find out by itself.
type Asker interface {
	// ShowFound shows the checklist as setup found it, before anything is asked or changed.
	ShowFound(checks []ng.Check) error
	// PickHarness returns the index in names of the harness the person picked.
	PickHarness(ctx context.Context, names []string) (int, error)
	// SigningIn says the named harness's sign-in is about to start, and may open the browser.
	SigningIn(name string) error
	ng.CodeAsker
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
	// Found is the checklist before anything changed.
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
	if in.Ask != nil {
		if err := in.Ask.ShowFound(plan.Checks); err != nil {
			return Result{}, fmt.Errorf("show the checklist: %w", err)
		}
	}

	var (
		picked ng.Harness
		failed failure
	)
	for _, action := range plan.Actions {
		switch action {
		case ng.WriteDefaultConfig:
			written, err := s.Config.WriteDefault(ctx)
			switch {
			case ctx.Err() != nil:
				return Result{}, fmt.Errorf("apply: %w", ctx.Err())
			case err != nil:
				found.Config.Problem = fmt.Errorf("apply: %w", err).Error()
				result.Left = ng.PlanSetup(found).Checks
				return result, nil
			case written:
				result.Applied = append(result.Applied, action)
			}
		case ng.PickHarness:
			if in.Ask == nil {
				continue
			}
			if picked, err = s.pick(ctx, in.Ask); err != nil {
				return Result{}, err
			}
		case ng.SignIn:
			if in.Ask == nil {
				continue
			}
			var applied []ng.SetupAction
			if applied, failed, err = s.applySignIn(ctx, in.Ask, found.Config.Harness, picked); err != nil {
				return Result{}, err
			}
			result.Applied = append(result.Applied, applied...)
		default:
			panic(fmt.Sprintf("setup: no way to apply %q", action))
		}
	}

	// The second look is what makes the result true: it reports what is there, not what was meant.
	if found.Config, err = s.findConfig(ctx); err != nil {
		return Result{}, err
	}
	if found.Harness, err = s.findHarness(ctx, found.Config); err != nil {
		return Result{}, err
	}
	if failed.why != "" {
		found.Harness.Name, found.Harness.Failed = failed.harness, failed.why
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
	if found.Config, err = s.findConfig(ctx); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.Harness, err = s.findHarness(ctx, found.Config); err != nil {
		return ng.SetupSnapshot{}, err
	}
	return found, nil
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

func (s Setup) findHarness(ctx context.Context, config ng.ConfigFile) (ng.HarnessFound, error) {
	var found ng.HarnessFound
	for _, h := range s.Harnesses {
		found.Offered = append(found.Offered, h.ID())
	}
	harness, ok := s.harness(config.Harness)
	if config.Problem != "" || !ok {
		return found, nil
	}
	found.Name = harness.Name()

	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	credential, stored, err := s.Keychain.Get(limited, harness.ID())
	switch {
	case ctx.Err() != nil:
		return ng.HarnessFound{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case errors.Is(err, context.DeadlineExceeded):
		found.Credential, found.Problem = ng.CredentialUnknown, fmt.Sprintf("the Keychain gave no answer after %s", probeTimeout)
	case err != nil:
		found.Credential, found.Problem = ng.CredentialUnknown, err.Error()
	case !stored:
		found.Credential = ng.CredentialMissing
	default:
		found.Credential = ng.CredentialStored
		if err := harness.CheckCredential(credential); err != nil {
			found.Credential, found.Problem = ng.CredentialMalformed, err.Error()
		}
	}
	return found, nil
}

func (s Setup) harness(id string) (ng.Harness, bool) {
	for _, h := range s.Harnesses {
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

// failure is why a sign-in did not end with a stored credential, and the harness it was for.
type failure struct {
	harness string
	why     string
}

// applySignIn signs in to the harness config picks, or else to picked. A sign-in that fails is a failure, not an error.
func (s Setup) applySignIn(ctx context.Context, ask Asker, pickedID string, picked ng.Harness) ([]ng.SetupAction, failure, error) {
	harness, alreadyPicked := s.harness(pickedID)
	if !alreadyPicked {
		harness = picked
	}
	if err := ask.SigningIn(harness.Name()); err != nil {
		return nil, failure{}, fmt.Errorf("sign in: %w", err)
	}
	err := s.signIn(ctx, ask, harness, !alreadyPicked)
	switch {
	case ctx.Err() != nil:
		return nil, failure{}, fmt.Errorf("apply: %w", ctx.Err())
	// The person gave up at a prompt, which ends the run as Ctrl-C does anywhere else.
	case errors.Is(err, context.Canceled):
		return nil, failure{}, err
	case err != nil:
		return nil, failure{harness: harness.Name(), why: err.Error()}, nil
	case alreadyPicked:
		return []ng.SetupAction{ng.SignIn}, failure{}, nil
	}
	return []ng.SetupAction{ng.PickHarness, ng.SignIn}, failure{}, nil
}

// signIn runs the harness's sign-in and stores the credential, then, when the harness was picked in this run, sets it in config.
// So a run cut short leaves the harness unpicked, and the next run asks again.
func (s Setup) signIn(ctx context.Context, ask ng.CodeAsker, harness ng.Harness, pickedNow bool) error {
	credential, err := harness.SignIn(ctx, ask)
	if err != nil {
		return err //nolint:wrapcheck // a harness's sign-in already says it was signing in
	}
	if err := harness.CheckCredential(credential); err != nil {
		return fmt.Errorf("sign in: %s handed back a malformed credential: %w", harness.Name(), err)
	}
	if err := s.Keychain.Set(ctx, harness.ID(), credential); err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	if pickedNow {
		if err := s.Config.SetHarness(ctx, harness.ID()); err != nil {
			return fmt.Errorf("pick a harness: %w", err)
		}
	}
	return nil
}
