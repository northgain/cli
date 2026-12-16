package ng

import (
	"fmt"
	"slices"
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
	// Harnesses is the ID of each harness the file adds, in its order.
	Harnesses []string
	// Problem says why the file can be neither read nor written, and is empty when it can.
	Problem string
}

// CredentialState is where a stored login stands.
type CredentialState string

// The states a login can be in. The zero value is CredentialMissing.
const (
	CredentialMissing   CredentialState = ""
	CredentialStored    CredentialState = "stored"
	CredentialMalformed CredentialState = "malformed"
	// CredentialUnknown means ng could not look, so nothing is known about it.
	CredentialUnknown CredentialState = "unknown"
)

// LoginFound is what setup found of a harness's login to one provider.
type LoginFound struct {
	Provider   string
	Credential CredentialState
	// Problem says why the credential is malformed or unknown.
	Problem string
}

// HarnessFound is what setup found of one harness.
type HarnessFound struct {
	ID string
	// Name is how the harness is shown, and is empty when ng has no harness by this ID.
	Name string
	// Logins holds one entry for each provider the harness has.
	Logins []LoginFound
	// Failed says why this run's login did not end with a stored credential.
	Failed string
	// NotAdded says why this run could not add the harness to the config file, after its login was stored.
	NotAdded string
	// NotChecked says why this run did not add a harness it picked: it could not check the harness's login.
	NotChecked string
}

// Supported reports whether ng has a harness by this ID.
func (h HarnessFound) Supported() bool {
	return h.Name != ""
}

// SetupSnapshot is what setup found on this Mac.
type SetupSnapshot struct {
	Docker Probe
	Tmux   Probe
	GitHub Probe
	Config ConfigFile
	// WroteConfig means this run wrote the config file.
	WroteConfig bool
	// Offered is the ID of every harness ng has.
	Offered []string
	// Harnesses holds one entry for each harness the config file adds, and one for a harness whose login failed as it was added.
	Harnesses []HarnessFound
}

// CheckState is where one item of the setup checklist stands.
type CheckState string

// The states a check can be in.
const (
	CheckOK      CheckState = "ok"
	CheckMissing CheckState = "missing"
	CheckBroken  CheckState = "broken"
)

// harnessesGroup heads the checks of the added harnesses, and names the one check that stands for them all when there are none to list.
const harnessesGroup = "Harnesses"

// Check is one line of the setup checklist. Diagnostic is set when State is not CheckOK.
type Check struct {
	Name string
	// Group is the heading the check is listed under, and is empty for a check that stands alone.
	Group string
	State CheckState
	// LoggedIn is each provider a harness check has a stored login to.
	LoggedIn []string
	// Wrote is the file this run wrote to make the check ok.
	Wrote      string
	Diagnostic Diagnostic
}

// SetupAction is one change setup makes to this Mac.
type SetupAction string

// The changes setup can make, in the order it makes them.
const (
	// WriteDefaultConfig writes the settings file ng ships.
	WriteDefaultConfig SetupAction = "write-default-config"
	// AddHarness asks the user which harness to use, and adds it to the config file.
	AddHarness SetupAction = "add-harness"
	// Login runs a harness's login and stores the credential in the Keychain.
	Login SetupAction = "login"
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
			brokenSummary: "gh has no working login for github.com",
			repair:        "gh auth login --hostname github.com",
		}),
		checkConfig(found.Config, found.WroteConfig),
	}}
	plan.Checks = append(plan.Checks, checkHarnesses(found)...)
	if !found.Config.Exists && found.Config.Problem == "" {
		plan.Actions = append(plan.Actions, WriteDefaultConfig)
	}
	switch {
	case found.Config.Problem != "":
	case len(found.Config.Harnesses) == 0:
		plan.Actions = append(plan.Actions, AddHarness, Login)
	case slices.ContainsFunc(found.Harnesses, NeedsLogin):
		plan.Actions = append(plan.Actions, Login)
	}
	return plan
}

// NeedsLogin reports whether setup logs in to found: no provider has a good login, and none could not be read.
// A login ng could not read may be stored, so a locked Keychain never starts a login.
func NeedsLogin(found HarnessFound) bool {
	return found.Supported() && !LoggedIn(found) && Unchecked(found) == nil
}

// LoggedIn reports whether found has a well-formed login stored to at least one provider, which is all a harness needs to be ready.
func LoggedIn(found HarnessFound) bool {
	return firstLogin(found, CredentialStored) != nil
}

// Unchecked returns the login that keeps ng from telling whether found is logged in: no good login is stored, and this one could not be read.
// It returns nil when ng can tell.
func Unchecked(found HarnessFound) *LoginFound {
	if LoggedIn(found) {
		return nil
	}
	return firstLogin(found, CredentialUnknown)
}

func firstLogin(found HarnessFound, state CredentialState) *LoginFound {
	for i := range found.Logins {
		if found.Logins[i].Credential == state {
			return &found.Logins[i]
		}
	}
	return nil
}

// LoginProvider is the provider setup logs in to for found: a malformed one, else the only one.
// It reports false when the harness has several providers and the user must pick.
func LoginProvider(found HarnessFound) (string, bool) {
	for _, login := range found.Logins {
		if login.Credential == CredentialMalformed {
			return login.Provider, true
		}
	}
	if len(found.Logins) == 1 {
		return found.Logins[0].Provider, true
	}
	return "", false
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

func checkConfig(found ConfigFile, wrote bool) Check {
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
	case wrote:
		return Check{Name: "Config", State: CheckOK, Wrote: found.Path}
	default:
		return Check{Name: "Config", State: CheckOK}
	}
}

func checkHarnesses(found SetupSnapshot) []Check {
	switch {
	case found.Config.Problem != "":
		return []Check{{Name: harnessesGroup, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the harnesses",
			Detail:   "the config file that adds them cannot be used",
		}}}
	case len(found.Harnesses) == 0:
		return []Check{{Name: harnessesGroup, State: CheckMissing, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "no harness is added",
			Detail:   found.Config.Path + ": harnesses is empty",
			Fix:      "ng setup",
		}}}
	}
	checks := make([]Check, 0, len(found.Harnesses))
	for _, harness := range found.Harnesses {
		check := checkHarness(found.Config.Path, found.Offered, harness)
		check.Group = harnessesGroup
		checks = append(checks, check)
	}
	return checks
}

func checkHarness(path string, offered []string, found HarnessFound) Check {
	diagnostic := Diagnostic{Severity: SeverityError, Reason: ReasonNotAuthenticated, Fix: "ng setup"}
	if !found.Supported() {
		// No fix is offered: only the user knows which harness they meant.
		return Check{Name: found.ID, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  fmt.Sprintf("ng has no harness named %q", found.ID),
			Detail:   fmt.Sprintf("%s: harnesses holds %q; ng has %s", path, found.ID, strings.Join(offered, ", ")),
		}}
	}
	check := Check{Name: found.Name}
	for _, login := range found.Logins {
		if login.Credential == CredentialStored {
			check.LoggedIn = append(check.LoggedIn, login.Provider)
		}
	}
	unknown, malformed := Unchecked(found), firstLogin(found, CredentialMalformed)
	switch {
	case found.NotChecked != "":
		check.State = CheckBroken
		diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  found.Name + " was not added, because ng could not check its login",
			Detail:   found.NotChecked,
		}
	// No fix is offered: the detail names the line to add by hand, and running setup again would fail the same way.
	case found.NotAdded != "":
		check.State = CheckMissing
		diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  found.Name + " is logged in but could not be added",
			Detail:   found.NotAdded,
		}
	case found.Failed != "":
		check.State = CheckMissing
		if malformed != nil {
			check.State = CheckBroken
		}
		diagnostic.Summary, diagnostic.Detail = found.Name+" login failed", found.Failed
	case LoggedIn(found):
		check.State = CheckOK
		return check
	case unknown != nil:
		check.State = CheckBroken
		diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the " + found.Name + " " + unknown.Provider + " login",
			Detail:   unknown.Problem,
		}
	case malformed != nil:
		check.State = CheckBroken
		diagnostic.Summary, diagnostic.Detail = "the stored "+found.Name+" "+malformed.Provider+" login is malformed", malformed.Problem
	default:
		check.State = CheckMissing
		diagnostic.Summary, diagnostic.Detail = found.Name+" is not logged in", "the Keychain holds no "+found.Name+" login"
	}
	check.Diagnostic = diagnostic
	return check
}
