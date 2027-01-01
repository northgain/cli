package ng

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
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
	// DefaultHarness is the ID of the harness an agent starts with when none is named, and is empty when the file names none.
	DefaultHarness string
	// Repos is each repo the file lists, in its order.
	Repos []Repo
	// DefaultRepos is what the file's default_repos picks of Repos.
	DefaultRepos RepoChoice
	// Problem says why the file can be neither read nor written, and is empty when it can.
	Problem string
}

// Require is an error saying to run ng setup when the file is not there, because only ng setup writes it.
func (c ConfigFile) Require() error {
	if c.Exists {
		return nil
	}
	return fmt.Errorf("%s does not exist: run ng setup", c.Path)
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

// CredentialStates is every state a login can be in, in the order ng lists them.
func CredentialStates() []CredentialState {
	return []CredentialState{CredentialStored, CredentialMissing, CredentialMalformed, CredentialUnknown}
}

// Words is how the login stands, in the words ng shows it in, to a person and to a program alike.
func (c CredentialState) Words() string {
	switch c {
	case CredentialMissing:
		return "not logged in"
	case CredentialStored:
		return "logged in"
	}
	return string(c)
}

// LoginFound is what setup found of a harness's login to one provider.
type LoginFound struct {
	Provider   string
	Credential CredentialState
	// Problem says why the credential is malformed or unknown.
	Problem string
}

// JudgeLogin says where a harness's login to provider stands, from what the Keychain holds for it.
func JudgeLogin(provider Provider, credential Secret, stored bool) LoginFound {
	found := LoginFound{Provider: provider.ID}
	if !stored {
		return found
	}
	found.Credential = CredentialStored
	if err := provider.Check(credential); err != nil {
		found.Credential, found.Problem = CredentialMalformed, err.Error()
	}
	return found
}

// HarnessFound is what setup found of one harness.
type HarnessFound struct {
	ID string
	// Name is how the harness is shown, and is empty when ng has no harness by this ID.
	Name string
	// Logins holds one entry for each provider the harness has.
	Logins []LoginFound
	// Default means the config file names this harness as the default.
	Default bool
}

// Supported reports whether ng has a harness by this ID.
func (h HarnessFound) Supported() bool {
	return h.Name != ""
}

// SetupSnapshot is what setup found on this Mac.
type SetupSnapshot struct {
	Docker Probe
	GitHub Probe
	Config ConfigFile
	// WroteConfig means this run wrote the config file.
	WroteConfig bool
	// Offered is the ID of every harness ng has.
	Offered []string
	// Harnesses holds one entry for each harness the config file adds, and one for a harness whose login failed as it was added.
	Harnesses []HarnessFound
	// KindFiles holds one entry for each file of an agent kind an older ng wrote.
	KindFiles []ShippedFile
	// KindsProblem says why ng could not look for the kind files, and is empty when it could.
	KindsProblem string
	// Repos holds one entry for each repo the config file lists.
	Repos []RepoFound
	// LaunchAgent is the one this ng wants, and LaunchAgentFound what this Mac holds of it.
	LaunchAgent      LaunchAgent
	LaunchAgentFound LaunchAgentFound
	// WroteLaunchAgent means this run installed it.
	WroteLaunchAgent bool
}

// CheckState is where one item of a checklist stands.
type CheckState string

// The states a check can be in.
const (
	CheckOK      CheckState = "ok"
	CheckMissing CheckState = "missing"
	CheckBroken  CheckState = "broken"
	// CheckOutdated means another ng wrote the thing, and setup removes it or writes its own.
	CheckOutdated CheckState = "outdated"
)

// harnessesGroup heads the checks of the added harnesses, and names the one check that stands for them all when there are none to list.
const harnessesGroup = "Harnesses"

// reposGroup heads the checks of the repos the config file lists.
const reposGroup = "Repos"

// defaultHarness names the check of which added harness is the default.
const defaultHarness = "Default"

const makeDefault = "ng harness default <harness>"

// Check is one line of a checklist, as ng setup and ng check print. Diagnostic is set when State is not CheckOK.
type Check struct {
	Name string
	// Group is the heading the check is listed under, and is empty for a check that stands alone.
	Group string
	State CheckState
	// LoggedIn is each provider a harness check has a stored login to.
	LoggedIn []string
	// Wrote is the file this run wrote to make the check ok, and Removed the one it removed because ng no longer ships it.
	Wrote   string
	Removed string
	// Default is the ID of the default harness, on the check of which harness that is.
	Default    string
	Diagnostic Diagnostic
}

// SetupAction is one change setup makes to this Mac.
type SetupAction string

// The changes setup makes by itself. A kind file's action is planned once for each file it is for, and a mirror's once for each repo.
const (
	// WriteDefaultConfig writes the settings file ng ships.
	WriteDefaultConfig SetupAction = "write-default-config"
	// RemoveKindFile removes a kind's file an older ng wrote, and the user never edited, that ng no longer ships.
	RemoveKindFile SetupAction = "remove-kind-file"
	// MakeMirror makes the mirror of a listed repo that has none.
	MakeMirror SetupAction = "make-mirror"
	// InstallLaunchAgent writes the LaunchAgent that keeps ng run going and has launchd load it, in place of one that differs.
	InstallLaunchAgent SetupAction = "install-launch-agent"
	// StartLaunchAgent has launchd start an ng run that ended as planned, which it does not start again by itself.
	StartLaunchAgent SetupAction = "start-launch-agent"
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
		CheckDocker(found.Docker),
		checkProgram(found.GitHub, program{
			name:          "GitHub",
			binary:        "gh",
			install:       "brew install gh",
			asked:         "gh auth status",
			brokenReason:  ReasonNotAuthenticated,
			brokenSummary: "gh has no working login for github.com",
			repair:        GhLoginCommand("github.com"),
		}),
		checkConfig(found.Config, found.WroteConfig),
		found.LaunchAgent.check(found.LaunchAgentFound, found.WroteLaunchAgent),
	}}
	plan.Checks = append(plan.Checks, checkKindFiles(found)...)
	plan.Checks = append(plan.Checks, checkHarnesses(found)...)
	plan.Checks = append(plan.Checks, checkRepos(found.Repos)...)
	if !found.Config.Exists && found.Config.Problem == "" {
		plan.Actions = append(plan.Actions, WriteDefaultConfig)
	}
	for _, file := range found.KindFiles {
		if action, _ := file.Action(); action == ShippedRemove {
			plan.Actions = append(plan.Actions, RemoveKindFile)
		}
	}
	for _, repo := range found.Repos {
		if action, needed := repo.Action(); needed {
			plan.Actions = append(plan.Actions, action)
		}
	}
	if action, needed := found.LaunchAgent.Action(found.LaunchAgentFound); needed {
		plan.Actions = append(plan.Actions, action)
	}
	return plan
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

// HarnessAction is something the user can do to one harness from setup.
type HarnessAction string

// The actions setup can offer on a harness, in the order it offers them.
const (
	AddHarness         HarnessAction = "add"
	LoginHarness       HarnessAction = "login"
	LogoutHarness      HarnessAction = "logout"
	MakeDefaultHarness HarnessAction = "make-default"
	RemoveHarness      HarnessAction = "remove"
)

// HarnessActions is what setup offers on found as it stands: Add for a harness not added, nothing for one ng does not support.
// An added harness offers Log in when it has a provider, Log out when a login may be stored, Make default unless it is the default, and always Remove.
func HarnessActions(found HarnessFound, added bool) []HarnessAction {
	switch {
	case !found.Supported():
		return nil
	case !added:
		return []HarnessAction{AddHarness}
	}
	var actions []HarnessAction
	if len(found.Logins) > 0 {
		actions = append(actions, LoginHarness)
	}
	if len(LogoutProviders(found)) > 0 {
		actions = append(actions, LogoutHarness)
	}
	if !found.Default {
		actions = append(actions, MakeDefaultHarness)
	}
	return append(actions, RemoveHarness)
}

// LogoutProviders are those whose login may be stored. A malformed or unreadable login counts, so it can still be removed.
func LogoutProviders(found HarnessFound) []string {
	var stored []string
	for _, login := range found.Logins {
		if login.Credential != CredentialMissing {
			stored = append(stored, login.Provider)
		}
	}
	return stored
}

// OpenChecks returns the checks that still need doing. A check that is only a warning is about something optional, and is not open.
func OpenChecks(checks []Check) []Check {
	var open []Check
	for _, check := range checks {
		if check.State != CheckOK && check.Diagnostic.Severity != SeverityWarning {
			open = append(open, check)
		}
	}
	return open
}

// NotOK returns every check that is not ok: the open ones and the warnings.
func NotOK(checks []Check) []Check {
	var notOK []Check
	for _, check := range checks {
		if check.State != CheckOK {
			notOK = append(notOK, check)
		}
	}
	return notOK
}

// ProbeOf is what a probe found, or a failed probe when err is set. limit is the time the probe was given.
func ProbeOf(found Probe, err error, limit time.Duration) Probe {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return Probe{State: ProbeFailed, Saw: "no answer after " + limit.String()}
	case err != nil:
		return Probe{State: ProbeFailed, Saw: err.Error()}
	}
	return found
}

// CheckDocker says whether Docker is there and answers.
func CheckDocker(found Probe) Check {
	return checkProgram(found, program{
		name:          "Docker",
		binary:        "docker",
		install:       "brew install --cask docker-desktop",
		asked:         "docker version",
		brokenReason:  ReasonNotRunning,
		brokenSummary: "Docker is not running",
		repair:        "open -a Docker",
	})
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

// Harnesses are optional, so a missing harness or login is a warning; a config file that names one ng cannot use is an error.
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
			Severity: SeverityWarning,
			Reason:   ReasonNotFound,
			Summary:  "no harness is added, so no agent can start yet",
			Detail:   found.Config.Path + ": harnesses is empty",
			Fix:      addHarness + "<harness>",
		}}}
	}
	checks := make([]Check, 0, len(found.Harnesses)+1)
	for _, harness := range found.Harnesses {
		check := checkHarness(found.Config.Path, found.Offered, harness)
		check.Group = harnessesGroup
		checks = append(checks, check)
	}
	return append(checks, checkDefaultHarness(found.Config, found.Harnesses))
}

// A default is optional, since an agent can be started with a harness named, so no default, or one no agent can start with, is a warning.
func checkDefaultHarness(config ConfigFile, added []HarnessFound) Check {
	check := Check{Name: defaultHarness, Group: harnessesGroup}
	for _, harness := range added {
		if harness.Default && harness.Supported() {
			check.State, check.Default = CheckOK, harness.ID
			return check
		}
	}
	if config.DefaultHarness == "" {
		check.State = CheckMissing
		check.Diagnostic = Diagnostic{
			Severity: SeverityWarning,
			Reason:   ReasonNotFound,
			Summary:  "no harness is the default",
			Detail:   config.Path + ": default_harness is empty",
			Fix:      makeDefault,
		}
		return check
	}
	check.State = CheckBroken
	check.Diagnostic = Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonUnusable,
		Summary:  "the default harness is not an added harness ng supports",
		Detail:   fmt.Sprintf("%s: default_harness is %q", config.Path, config.DefaultHarness),
		Fix:      makeDefault,
	}
	return check
}

func checkHarness(path string, offered []string, found HarnessFound) Check {
	if !found.Supported() {
		check := Check{Name: found.ID, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  noSuchHarness(found.ID),
			Detail:   fmt.Sprintf("%s: harnesses holds %q; ng has %s", path, found.ID, strings.Join(offered, ", ")),
		}}
		// Any other name would need quoting to be a command the user can copy, so the detail alone says what to take out.
		if IsHarnessID(found.ID) {
			check.Diagnostic.Fix = "ng harness rm " + found.ID
		}
		return check
	}
	check := Check{Name: found.Name}
	for _, login := range found.Logins {
		if login.Credential == CredentialStored {
			check.LoggedIn = append(check.LoggedIn, login.Provider)
		}
	}
	if LoggedIn(found) {
		check.State = CheckOK
		return check
	}
	if unknown := Unchecked(found); unknown != nil {
		check.State, check.Diagnostic = CheckBroken, Diagnostic{
			Severity: SeverityWarning,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the " + found.Name + " " + unknown.Provider + " login",
			Detail:   unknown.Problem,
		}
		return check
	}
	check.State, check.Diagnostic = CheckMissing, notLoggedIn(found)
	if firstLogin(found, CredentialMalformed) != nil {
		check.State = CheckBroken
	}
	return check
}

// notLoggedIn warns that found holds no good login, naming a malformed one when there is one.
func notLoggedIn(found HarnessFound) Diagnostic {
	if malformed := firstLogin(found, CredentialMalformed); malformed != nil {
		return malformedLogin(found, *malformed)
	}
	return Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotAuthenticated,
		Summary:  found.Name + " is not logged in",
		Detail:   "the Keychain holds no " + found.Name + " login",
		Fix:      LoginCommand(found.ID, ""),
	}
}

func malformedLogin(found HarnessFound, login LoginFound) Diagnostic {
	return Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonNotAuthenticated,
		Summary:  "the stored " + found.Name + " " + login.Provider + " login is malformed",
		Detail:   login.Problem,
		Fix:      providerLoginCommand(found.ID, login.Provider, len(found.Logins)),
	}
}

// checkRepos checks the mirror of each listed repo. A repo is listed only when it is added, so a mirror it lacks is an error.
func checkRepos(repos []RepoFound) []Check {
	checks := make([]Check, 0, len(repos))
	for _, found := range repos {
		checks = append(checks, found.check())
	}
	return checks
}
