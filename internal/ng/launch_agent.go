package ng

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// launchAgentLabel names a release's LaunchAgent, and starts the name of each build's.
const launchAgentLabel = "com.northgain.ng"

// programDigits is how many hex digits of its program's hash name a build's LaunchAgent.
const programDigits = 16

var buildLabel = regexp.MustCompile(`^` + regexp.QuoteMeta(launchAgentLabel) + `\.[0-9a-f]{` + strconv.Itoa(programDigits) + `}$`)

// goRunFolder is a folder go run leaves a program in: a temporary one, or Go's cache.
var goRunFolder = regexp.MustCompile(`/go-build[0-9]*/`)

// LaunchAgents is where this Mac keeps the user's LaunchAgents, and where ng keeps what each of its own prints.
type LaunchAgents struct {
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
func (a LaunchAgents) For(line HubLine, program, searchPath string) LaunchAgent {
	label := launchAgentLabel
	if line == BuildHub {
		label += "." + hashOf(programDigits, program)
	}
	return LaunchAgent{Label: label, File: a.file(label), Log: a.log(label), Program: program, SearchPath: searchPath}
}

func (a LaunchAgents) file(label string) string { return filepath.Join(a.Dir, label+".plist") }

func (a LaunchAgents) log(label string) string { return filepath.Join(a.Logs, label+".log") }

// Domain is the user's desktop session, as launchctl names it.
func (a LaunchAgents) Domain() string { return "gui/" + strconv.Itoa(a.UID) }

// Target is the LaunchAgent named label, as launchctl names it.
func (a LaunchAgents) Target(label string) string { return a.Domain() + "/" + label }

// IsBuildLabel reports whether label is one ng gives a build's LaunchAgent.
func IsBuildLabel(label string) bool { return buildLabel.MatchString(label) }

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

// LaunchAgentFound is what this Mac holds of a LaunchAgent.
type LaunchAgentFound struct {
	File LaunchAgentFile
	// Loaded means launchd has it.
	Loaded bool
	// Runs means an ng run runs for this ng's hub, launchd's or one the user started.
	Runs bool
	// Problem is why ng could not look, and Failed why this run of setup could not install or start it.
	Problem string
	Failed  string
}

// There reports whether anything of the LaunchAgent is on this Mac.
func (f LaunchAgentFound) There() bool { return f.File != LaunchAgentMissing || f.Loaded }

// Action is what setup does to the LaunchAgent, and false when it does nothing.
func (a LaunchAgent) Action(found LaunchAgentFound) (SetupAction, bool) {
	switch {
	case a.refused() != nil, found.Problem != "", found.Failed != "":
		return "", false
	case found.File != LaunchAgentCurrent, !found.Loaded:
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

// runCheck names the check of whether ng run is kept going.
const runCheck = "ng run"

func (a LaunchAgent) check(found LaunchAgentFound, wrote bool) Check {
	open := func(state CheckState, reason Reason, summary, detail, fix string) Check {
		return Check{Name: runCheck, State: state, Diagnostic: Diagnostic{Severity: SeverityError, Reason: reason, Summary: summary, Detail: detail, Fix: fix}}
	}
	refused := a.refused()
	switch {
	case refused != nil:
		return Check{Name: runCheck, State: CheckBroken, Diagnostic: *refused}
	case found.Problem != "":
		return open(CheckBroken, ReasonCheckFailed, "ng could not check the LaunchAgent that keeps ng run going", found.Problem, "")
	case found.Failed != "":
		return open(CheckBroken, ReasonNotRunning, "ng could not have launchd keep ng run going", found.Failed, "")
	case found.File == LaunchAgentMissing:
		return open(CheckMissing, ReasonNotFound, "nothing keeps ng run going", a.File+": not found", "ng setup")
	case found.File == LaunchAgentOutdated:
		return open(CheckOutdated, ReasonOutdated, "the LaunchAgent that keeps ng run going is not as this ng writes it", a.File, "ng setup")
	case !found.Loaded:
		return open(CheckBroken, ReasonNotRunning, "launchd has not loaded the LaunchAgent that keeps ng run going", a.File, "ng setup")
	case !found.Runs:
		return open(CheckBroken, ReasonNotRunning, "ng run is stopped, and launchd does not start it again after a planned stop", a.Label, "ng setup")
	case wrote:
		return Check{Name: runCheck, State: CheckOK, Wrote: a.File}
	}
	return Check{Name: runCheck, State: CheckOK}
}

// InstalledLaunchAgent is one LaunchAgent of an ng as found on this Mac, from its file.
type InstalledLaunchAgent struct {
	Label string
	// Program is the ng it runs, and is empty when the file does not say.
	Program string
	Loaded  bool
}

// OtherLaunchAgent is another build's LaunchAgent on this Mac, with the commands that remove it. ng never removes it itself.
type OtherLaunchAgent struct {
	Label          string   `json:"label"`
	Program        string   `json:"program"`
	Loaded         bool     `json:"loaded"`
	RemoveCommands []string `json:"remove_commands"`
}

// Others is every other build's LaunchAgent among installed. The releases' is never one, as no command ng prints removes it.
func (a LaunchAgents) Others(own LaunchAgent, installed []InstalledLaunchAgent) []OtherLaunchAgent {
	var others []OtherLaunchAgent
	for _, found := range installed {
		if found.Label == own.Label || !IsBuildLabel(found.Label) {
			continue
		}
		other := OtherLaunchAgent{Label: found.Label, Program: Printable(found.Program), Loaded: found.Loaded}
		if found.Loaded {
			other.RemoveCommands = append(other.RemoveCommands, "launchctl bootout "+a.Target(found.Label))
		}
		other.RemoveCommands = append(other.RemoveCommands, "rm -f "+ShellWord(a.file(found.Label))+" "+ShellWord(a.log(found.Label)))
		others = append(others, other)
	}
	return others
}
