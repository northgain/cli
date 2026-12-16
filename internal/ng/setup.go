package ng

import (
	"fmt"
	"strings"
)

// ProbeState is the outcome of one look at a program this Mac needs.
type ProbeState string

// The outcomes a probe can have. The zero value is ProbeMissing.
const (
	ProbeMissing ProbeState = ""
	ProbeWorking ProbeState = "working"
	// ProbeBroken means the program answered, and the answer was no.
	ProbeBroken ProbeState = "broken"
	// ProbeFailed means the program could not be asked, so nothing is known about it.
	ProbeFailed ProbeState = "failed"
)

// Probe is what one look at a program found.
type Probe struct {
	State ProbeState
	// Saw is the program's own answer: its version when it works, its complaint when it does not.
	Saw string
}

// ConfigFile is ng's settings file and whether it is there.
type ConfigFile struct {
	Path   string
	Exists bool
	// Harness is the harness the file picks, and empty when it picks none.
	Harness string
	// Problem says why the file can be neither read nor written, and is empty when it can.
	Problem string
}

// CredentialState is where the stored credential of the picked harness stands.
type CredentialState string

// The states a credential can be in. The zero value is CredentialMissing.
const (
	CredentialMissing   CredentialState = ""
	CredentialStored    CredentialState = "stored"
	CredentialMalformed CredentialState = "malformed"
	// CredentialUnknown means ng could not look, so nothing is known about it.
	CredentialUnknown CredentialState = "unknown"
)

// HarnessFound is what setup found of the harness the config file picks.
type HarnessFound struct {
	// Name is how the picked harness is shown, and is empty when ng has no harness by the picked ID.
	// After a failed sign-in it is the harness that was tried.
	Name string
	// Offered is the ID of every harness ng has.
	Offered    []string
	Credential CredentialState
	// Problem says why the credential is malformed or unknown.
	Problem string
	// Failed says why this run's sign-in did not end with a stored credential.
	Failed string
}

// SetupSnapshot is what setup found on this Mac.
type SetupSnapshot struct {
	Docker  Probe
	Tmux    Probe
	GitHub  Probe
	Config  ConfigFile
	Harness HarnessFound
}

// CheckState is where one item of the setup checklist stands.
type CheckState string

// The states a check can be in.
const (
	CheckOK      CheckState = "ok"
	CheckMissing CheckState = "missing"
	CheckBroken  CheckState = "broken"
)

// Check is one line of the setup checklist. Diagnostic is set when State is not CheckOK.
type Check struct {
	Name       string
	State      CheckState
	Diagnostic Diagnostic
}

// SetupAction is one change setup makes to this Mac.
type SetupAction string

// The changes setup can make, in the order it makes them.
const (
	// WriteDefaultConfig writes the settings file ng ships.
	WriteDefaultConfig SetupAction = "write-default-config"
	// PickHarness asks the user which harness to use, and sets it in the config file.
	PickHarness SetupAction = "pick-harness"
	// SignIn runs the picked harness's sign-in and stores the credential in the Keychain.
	SignIn SetupAction = "sign-in"
)

// SetupPlan is the checklist, and what setup can do about it by itself.
type SetupPlan struct {
	Checks  []Check
	Actions []SetupAction
}

// PlanSetup compares what setup found to a Mac that is ready for ng.
// A Fix is a command for the user to run. Setup never installs a program.
func PlanSetup(found SetupSnapshot) SetupPlan {
	plan := SetupPlan{Checks: []Check{
		checkProgram(found.Docker, program{
			name:          "Docker",
			binary:        "docker",
			install:       "brew install --cask docker-desktop",
			asked:         "docker version",
			brokenReason:  ReasonNotRunning,
			brokenSummary: "Docker is not running",
			repair:        "open -a Docker",
		}),
		checkProgram(found.Tmux, program{
			name:          "tmux",
			binary:        "tmux",
			install:       "brew install tmux",
			asked:         "tmux -V",
			brokenReason:  ReasonNotRunning,
			brokenSummary: "tmux does not run",
			repair:        "brew reinstall tmux",
		}),
		checkProgram(found.GitHub, program{
			name:          "GitHub",
			binary:        "gh",
			install:       "brew install gh",
			asked:         "gh auth status",
			brokenReason:  ReasonNotAuthenticated,
			brokenSummary: "gh has no working sign-in for github.com",
			repair:        "gh auth login --hostname github.com",
		}),
		checkConfig(found.Config),
		checkHarness(found.Config, found.Harness),
	}}
	if !found.Config.Exists && found.Config.Problem == "" {
		plan.Actions = append(plan.Actions, WriteDefaultConfig)
	}
	switch {
	case found.Config.Problem != "":
	case found.Config.Harness == "":
		plan.Actions = append(plan.Actions, PickHarness, SignIn)
	case found.Harness.Name != "" && (found.Harness.Credential == CredentialMissing || found.Harness.Credential == CredentialMalformed):
		plan.Actions = append(plan.Actions, SignIn)
	}
	return plan
}

// OpenChecks returns the checks that still need doing.
func OpenChecks(checks []Check) []Check {
	var open []Check
	for _, check := range checks {
		if check.State != CheckOK {
			open = append(open, check)
		}
	}
	return open
}

type program struct {
	name          string
	binary        string
	install       string
	asked         string
	brokenReason  Reason
	brokenSummary string
	repair        string
}

func checkProgram(found Probe, p program) Check {
	switch found.State {
	case ProbeWorking:
		return Check{Name: p.name, State: CheckOK}
	case ProbeBroken:
		return Check{Name: p.name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   p.brokenReason,
			Summary:  p.brokenSummary,
			Detail:   p.asked + ": " + found.Saw,
			Fix:      p.repair,
		}}
	case ProbeFailed:
		// No fix is offered: ng does not know what is wrong, and a guessed command would mislead.
		return Check{Name: p.name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check " + p.binary,
			Detail:   p.asked + ": " + found.Saw,
		}}
	default:
		return Check{Name: p.name, State: CheckMissing, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  p.binary + " is not installed",
			Detail:   p.binary + ": not found on PATH",
			Fix:      p.install,
		}}
	}
}

func checkConfig(found ConfigFile) Check {
	switch {
	case found.Problem != "":
		return Check{Name: "Config", State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "ng cannot use its config file",
			Detail:   found.Problem,
		}}
	case !found.Exists:
		return Check{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "ng has no config file",
			Detail:   found.Path + ": not found",
			Fix:      "ng setup",
		}}
	default:
		return Check{Name: "Config", State: CheckOK}
	}
}

func checkHarness(config ConfigFile, found HarnessFound) Check {
	const name = "Harness"
	diagnostic := Diagnostic{Severity: SeverityError, Reason: ReasonNotAuthenticated, Fix: "ng setup"}
	switch {
	case config.Problem != "":
		return Check{Name: name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the harness",
			Detail:   "the config file that picks it cannot be used",
		}}
	// A harness picked in a run whose sign-in failed is not saved, so the failure comes before the pick.
	case found.Failed != "":
		state := CheckMissing
		if found.Credential == CredentialMalformed {
			state = CheckBroken
		}
		diagnostic.Summary, diagnostic.Detail = found.Name+" sign-in failed", found.Failed
		return Check{Name: name, State: state, Diagnostic: diagnostic}
	case config.Harness == "":
		return Check{Name: name, State: CheckMissing, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "no harness is picked",
			Detail:   config.Path + ": harness is not set",
			Fix:      "ng setup",
		}}
	case found.Name == "":
		// No fix is offered: only the user knows which harness they meant.
		return Check{Name: name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  fmt.Sprintf("ng has no harness named %q", config.Harness),
			Detail:   fmt.Sprintf("%s: harness = %q; ng has %s", config.Path, config.Harness, strings.Join(found.Offered, ", ")),
		}}
	case found.Credential == CredentialStored:
		return Check{Name: name, State: CheckOK}
	case found.Credential == CredentialUnknown:
		return Check{Name: name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the " + found.Name + " sign-in",
			Detail:   found.Problem,
		}}
	case found.Credential == CredentialMalformed:
		diagnostic.Summary, diagnostic.Detail = "the stored "+found.Name+" sign-in is malformed", found.Problem
		return Check{Name: name, State: CheckBroken, Diagnostic: diagnostic}
	default:
		diagnostic.Summary, diagnostic.Detail = found.Name+" is not signed in", "the Keychain holds no "+found.Name+" sign-in"
		return Check{Name: name, State: CheckMissing, Diagnostic: diagnostic}
	}
}
