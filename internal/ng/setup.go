package ng

// Probe is what one look at a program this Mac needs found.
type Probe struct {
	Installed bool
	Working   bool
	// Outdated says the program is too old to answer what it was asked.
	Outdated bool
	// Saw is the program's own answer: its version when it works, its complaint when it does not.
	Saw string
}

// ConfigFile is ng's settings file and whether it is there.
type ConfigFile struct {
	Path   string
	Exists bool
}

// SetupSnapshot is what setup found on this Mac.
type SetupSnapshot struct {
	Docker Probe
	Tmux   Probe
	GitHub Probe
	Config ConfigFile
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

// WriteDefaultConfig writes the settings file ng ships.
const WriteDefaultConfig SetupAction = "write-default-config"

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
			upgrade:       "brew upgrade --cask docker-desktop",
			asked:         "docker version",
			brokenReason:  ReasonNotRunning,
			brokenSummary: "Docker is not running",
			repair:        "open -a Docker",
		}),
		checkProgram(found.Tmux, program{
			name:          "tmux",
			binary:        "tmux",
			install:       "brew install tmux",
			upgrade:       "brew upgrade tmux",
			asked:         "tmux -V",
			brokenReason:  ReasonNotRunning,
			brokenSummary: "tmux does not run",
			repair:        "brew reinstall tmux",
		}),
		checkProgram(found.GitHub, program{
			name:          "GitHub",
			binary:        "gh",
			install:       "brew install gh",
			upgrade:       "brew upgrade gh",
			asked:         "gh auth status",
			brokenReason:  ReasonNotAuthenticated,
			brokenSummary: "gh has no working sign-in for github.com",
			repair:        "gh auth login --hostname github.com",
		}),
		checkConfig(found.Config),
	}}
	if !found.Config.Exists {
		plan.Actions = append(plan.Actions, WriteDefaultConfig)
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
	upgrade       string
	asked         string
	brokenReason  Reason
	brokenSummary string
	repair        string
}

func checkProgram(found Probe, p program) Check {
	switch {
	case !found.Installed:
		return Check{Name: p.name, State: CheckMissing, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  p.binary + " is not installed",
			Detail:   p.binary + ": not found on PATH",
			Fix:      p.install,
		}}
	case found.Outdated:
		return Check{Name: p.name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonOutdated,
			Summary:  p.binary + " is too old for ng",
			Detail:   p.asked + ": " + found.Saw,
			Fix:      p.upgrade,
		}}
	case !found.Working:
		return Check{Name: p.name, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   p.brokenReason,
			Summary:  p.brokenSummary,
			Detail:   p.asked + ": " + found.Saw,
			Fix:      p.repair,
		}}
	default:
		return Check{Name: p.name, State: CheckOK}
	}
}

func checkConfig(found ConfigFile) Check {
	if found.Exists {
		return Check{Name: "Config", State: CheckOK}
	}
	return Check{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  "ng has no config file",
		Detail:   found.Path + ": not found",
		Fix:      "ng setup",
	}}
}
