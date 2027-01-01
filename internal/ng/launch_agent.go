package ng

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const launchAgentLabel = "com.northgain.ng"

// programDigits is how many hex digits of its program's hash name a build's LaunchAgent.
const programDigits = 16

var anyLabel = regexp.MustCompile(`^` + regexp.QuoteMeta(launchAgentLabel) + `(\.[0-9a-f]{` + strconv.Itoa(programDigits) + `})?$`)

// goRunFolder is a folder go run leaves a program in: a temporary one, or Go's cache.
var goRunFolder = regexp.MustCompile(`/go-build[0-9]*/`)

// LaunchAgentPlace is where this Mac keeps the user's LaunchAgents, and where ng keeps what each of its own prints.
type LaunchAgentPlace struct {
	Dir  string
	Logs string
	// UID is the user whose desktop session launchd runs them in.
	UID int
}

// LaunchAgent is what launchd is told to keep ng run going with.
type LaunchAgent struct {
	Label string
	// File is what launchd reads it from, and Log what its ng run prints to.
	File string
	Log  string
	// Program is the file of the ng it runs, and is empty when ng could not find its own.
	Program string
	// SearchPath is the PATH its ng run has, since launchd gives it none of the user's.
	SearchPath string
}

// For is the LaunchAgent of the ng at program. Every release shares one.
// A build's is named by where its program is, not by what is in it, so a build made again there keeps its LaunchAgent and leaves none behind.
func (p LaunchAgentPlace) For(line HubLine, program string) LaunchAgent {
	label := launchAgentLabel
	if line == BuildHub {
		label += "." + hashOf(programDigits, program)
	}
	return LaunchAgent{Label: label, File: p.file(label), Log: p.log(label), Program: program}
}

func (p LaunchAgentPlace) file(label string) string { return filepath.Join(p.Dir, label+".plist") }

func (p LaunchAgentPlace) log(label string) string { return filepath.Join(p.Logs, label+".log") }

// Domain is the user's desktop session, as launchctl names it.
func (p LaunchAgentPlace) Domain() string { return "gui/" + strconv.Itoa(p.UID) }

// Target is the LaunchAgent named label, as launchctl names it.
func (p LaunchAgentPlace) Target(label string) string { return p.Domain() + "/" + label }

// IsLaunchAgentLabel reports whether label is one ng gives a LaunchAgent, the releases' or a build's.
func IsLaunchAgentLabel(label string) bool { return anyLabel.MatchString(label) }

// LaunchAgentSearchPath is the PATH of ng run under launchd, for the user whose home is home and the docker at docker, which is empty when none was found.
// It is a fixed list rather than the terminal's own PATH, which differs between terminals, so a second setup would change the file.
func LaunchAgentSearchPath(home, docker string) string {
	folders := []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".docker", "bin"), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if folder := filepath.Dir(docker); filepath.IsAbs(docker) && !slices.Contains(folders, folder) {
		folders = append([]string{folder}, folders...)
	}
	return strings.Join(folders, ":")
}

// LaunchAgentFile is how a LaunchAgent's file stands.
type LaunchAgentFile string

// The ways a LaunchAgent's file can stand. The zero value is LaunchAgentMissing.
const (
	LaunchAgentMissing LaunchAgentFile = ""
	LaunchAgentCurrent LaunchAgentFile = "current"
	// LaunchAgentOutdated is a file that is not as this ng writes it.
	LaunchAgentOutdated LaunchAgentFile = "outdated"
)

// LaunchAgentState is what this Mac holds of a LaunchAgent.
type LaunchAgentState struct {
	File LaunchAgentFile
	// Loaded means launchd has it.
	Loaded bool
}

// There reports whether anything of the LaunchAgent is on this Mac.
func (s LaunchAgentState) There() bool { return s.File != LaunchAgentMissing || s.Loaded }

// LaunchAgentFound is a LaunchAgent as setup found it, and what the run did to it.
type LaunchAgentFound struct {
	State LaunchAgentState
	// Runs means an ng run runs for this ng's hub, launchd's or one the user started.
	Runs bool
	// Problem is why ng could not look.
	Problem string
	// Wrote means this run installed it, and Failed is why this run could not install or start it, or why its ng run did not run then.
	Wrote  bool
	Failed string
}

// Action is what setup does to the LaunchAgent, and false when it does nothing.
func (a LaunchAgent) Action(found LaunchAgentFound) (SetupAction, bool) {
	switch {
	case a.refused() != nil, found.Problem != "", found.Failed != "":
		return "", false
	case found.State.File != LaunchAgentCurrent, !found.State.Loaded:
		return InstallLaunchAgent, true
	case !found.Runs:
		return StartLaunchAgent, true
	}
	return "", false
}

// refused is why launchd could not run this ng again.
func (a LaunchAgent) refused() *Diagnostic {
	if a.Program == "" {
		return &Diagnostic{Severity: SeverityError, Reason: ReasonCheckFailed, Summary: "ng could not find its own program, which launchd would run"}
	}
	if goRunFolder.MatchString(a.Program) {
		return &Diagnostic{
			Severity: SeverityError, Reason: ReasonUnusable,
			Summary: "launchd cannot keep an ng started with go run going",
			Detail:  a.Program + ": Go deletes it, or builds it elsewhere next time",
			Fix:     "go build -o <path> ./cmd/ng && <path> setup",
		}
	}
	return nil
}

const runCheck = "ng run"

func (a LaunchAgent) check(found LaunchAgentFound) Check {
	check := Check{Name: runCheck, State: CheckBroken}
	if found.Wrote {
		check.Wrote = a.File
	}
	refused := a.refused()
	switch {
	case refused != nil:
		check.Diagnostic = *refused
	case found.Problem != "":
		check.Diagnostic = Diagnostic{Reason: ReasonCheckFailed, Summary: "ng could not check the LaunchAgent that keeps ng run going", Detail: found.Problem}
	case found.Failed != "":
		check.Diagnostic = Diagnostic{
			Reason: ReasonNotRunning, Summary: "ng could not have launchd keep ng run going",
			Detail: found.Failed + "\nmacOS starts nothing that is turned off in System Settings, General, Login Items",
		}
	case found.State.File == LaunchAgentMissing:
		check.State = CheckMissing
		check.Diagnostic = Diagnostic{Reason: ReasonNotFound, Summary: "nothing keeps ng run going", Detail: a.File + ": not found", Fix: "ng setup"}
	case found.State.File == LaunchAgentOutdated:
		check.State = CheckOutdated
		check.Diagnostic = Diagnostic{Reason: ReasonOutdated, Summary: "the LaunchAgent that keeps ng run going is not as this ng writes it", Detail: a.File, Fix: "ng setup"}
	case !found.State.Loaded:
		check.Diagnostic = Diagnostic{Reason: ReasonNotRunning, Summary: "launchd has not loaded the LaunchAgent that keeps ng run going", Detail: a.File, Fix: "ng setup"}
	case !found.Runs:
		check.Diagnostic = Diagnostic{
			Reason: ReasonNotRunning, Summary: "ng run is not running", Fix: "ng setup",
			Detail: "launchd starts it again within a minute, unless it was stopped on purpose: when it failed, " + a.Log + " says why",
		}
	default:
		check.State = CheckOK
		return check
	}
	check.Diagnostic.Severity = SeverityError
	return check
}

// InstalledLaunchAgent is one LaunchAgent of an ng as found on this Mac, from its file.
type InstalledLaunchAgent struct {
	Label string
	// Program is the ng it runs, and is empty when the file does not say.
	Program string
	Loaded  bool
}

// OtherLaunchAgent is a LaunchAgent on this Mac that is not this ng's, with the commands that remove it. ng never removes it itself.
type OtherLaunchAgent struct {
	Label          string   `json:"label"`
	Program        string   `json:"program"`
	Loaded         bool     `json:"loaded"`
	RemoveCommands []string `json:"remove_commands"`
}

// Others is every other build's LaunchAgent among installed.
// The releases' is one only when it runs this build, which was then built over the release it was made for, so no release needs it.
func (p LaunchAgentPlace) Others(own LaunchAgent, installed []InstalledLaunchAgent) []OtherLaunchAgent {
	var others []OtherLaunchAgent
	for _, found := range installed {
		if found.Label == own.Label || found.Label == launchAgentLabel && (own.Program == "" || found.Program != own.Program) {
			continue
		}
		other := OtherLaunchAgent{Label: found.Label, Program: Printable(found.Program), Loaded: found.Loaded}
		if found.Loaded {
			other.RemoveCommands = append(other.RemoveCommands, "launchctl bootout "+p.Target(found.Label))
		}
		other.RemoveCommands = append(other.RemoveCommands, "rm -f "+ShellWord(p.file(found.Label))+" "+ShellWord(p.log(found.Label)))
		others = append(others, other)
	}
	return others
}
