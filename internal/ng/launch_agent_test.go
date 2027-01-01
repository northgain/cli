package ng

import (
	"slices"
	"strings"
	"testing"
)

func testLaunchAgents() LaunchAgentPlace {
	return LaunchAgentPlace{Dir: "/Users/dev/Library/LaunchAgents", Logs: "/Users/dev/.local/state/ng/logs", UID: 501}
}

func TestLaunchAgentPlace_For(t *testing.T) {
	agents := testLaunchAgents()
	release := agents.For(ReleaseHub, "/Users/dev/.local/bin/ng")
	moved := agents.For(ReleaseHub, "/opt/ng")
	build := agents.For(BuildHub, "/tmp/ng-254/ng")
	rebuilt := agents.For(BuildHub, "/tmp/ng-254/ng")
	other := agents.For(BuildHub, "/tmp/ng-255/ng")

	if release.Label != "com.northgain.ng" || moved.Label != release.Label {
		t.Errorf("releases are %q and %q, want both com.northgain.ng", release.Label, moved.Label)
	}
	if !strings.HasPrefix(build.Label, "com.northgain.ng.") || rebuilt.Label != build.Label || other.Label == build.Label {
		t.Errorf("builds are %q, %q and %q, want one name for each program's place", build.Label, rebuilt.Label, other.Label)
	}
	if release.File != "/Users/dev/Library/LaunchAgents/com.northgain.ng.plist" || release.Log != "/Users/dev/.local/state/ng/logs/com.northgain.ng.log" {
		t.Errorf("file %q and log %q, want each named by the label", release.File, release.Log)
	}
}

func TestLaunchAgentPlace_Others(t *testing.T) {
	agents := testLaunchAgents()
	build, other := agents.For(BuildHub, "/tmp/ng-254/ng"), agents.For(BuildHub, "/tmp/my builds/ng")
	release := agents.For(ReleaseHub, "/Users/dev/.local/bin/ng")
	listed := []InstalledLaunchAgent{
		{Label: release.Label, Program: release.Program, Loaded: true},
		{Label: build.Label, Program: build.Program},
		{Label: other.Label, Program: other.Program, Loaded: true},
	}
	over := agents.For(BuildHub, release.Program)

	fromRelease, fromBuild := agents.Others(release, listed), agents.Others(build, listed)

	if len(fromRelease) != 2 || len(fromBuild) != 1 || fromBuild[0].Label != other.Label {
		t.Fatalf("a release lists %+v and a build %+v, want both builds' and the other build's", fromRelease, fromBuild)
	}
	if got := agents.Others(over, listed[:1]); len(got) != 1 || got[0].Label != release.Label {
		t.Errorf("a build made over the release lists %+v, want the release's LaunchAgent, which now runs it", got)
	}
	if got := agents.Others(agents.For(BuildHub, ""), []InstalledLaunchAgent{{Label: release.Label}}); len(got) != 0 {
		t.Errorf("a build that cannot find its own program lists %+v, want nothing of the release's", got)
	}
	remove := "rm -f " + build.File + " " + build.Log
	if got := fromRelease[0].RemoveCommands; !slices.Equal(got, []string{remove}) {
		t.Errorf("one that is not loaded is removed with %q, want only %q", got, remove)
	}
	if got := fromRelease[1].RemoveCommands; len(got) != 2 || got[0] != "launchctl bootout gui/501/"+other.Label {
		t.Errorf("a loaded one is removed with %q, want launchd to stop it first", got)
	}
}

func TestLaunchAgentSearchPath(t *testing.T) {
	tests := []struct {
		name, docker, want string
	}{
		{name: "docker in a usual folder adds none", docker: "/usr/local/bin/docker", want: "/opt/homebrew/bin:/usr/local/bin:/Users/dev/.docker/bin:/usr/bin:/bin:/usr/sbin:/sbin"},
		{name: "docker in any other is looked for there first", docker: "/Users/dev/.orbstack/bin/docker", want: "/Users/dev/.orbstack/bin:/opt/homebrew/bin:/usr/local/bin:/Users/dev/.docker/bin:/usr/bin:/bin:/usr/sbin:/sbin"},
		{name: "docker that was not found adds none", want: "/opt/homebrew/bin:/usr/local/bin:/Users/dev/.docker/bin:/usr/bin:/bin:/usr/sbin:/sbin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LaunchAgentSearchPath("/Users/dev", tt.docker); got != tt.want {
				t.Errorf("LaunchAgentSearchPath() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanSetup_LaunchAgent(t *testing.T) {
	agent := testLaunchAgents().For(ReleaseHub, "/Users/dev/.local/bin/ng")
	tests := []struct {
		name    string
		program string
		found   LaunchAgentFound
		state   CheckState
		reason  Reason
		fix     string
		action  SetupAction
	}{
		{name: "one that keeps ng run going", found: LaunchAgentFound{State: LaunchAgentState{File: LaunchAgentCurrent, Loaded: true}, Runs: true}, state: CheckOK},
		{name: "none", found: LaunchAgentFound{}, state: CheckMissing, reason: ReasonNotFound, fix: "ng setup", action: InstallLaunchAgent},
		{name: "loaded with its file gone", found: LaunchAgentFound{State: LaunchAgentState{Loaded: true}, Runs: true}, state: CheckMissing, reason: ReasonNotFound, fix: "ng setup", action: InstallLaunchAgent},
		{name: "another ng's file", found: LaunchAgentFound{State: LaunchAgentState{File: LaunchAgentOutdated, Loaded: true}, Runs: true}, state: CheckOutdated, reason: ReasonOutdated, fix: "ng setup", action: InstallLaunchAgent},
		{name: "a file launchd has not loaded", found: LaunchAgentFound{State: LaunchAgentState{File: LaunchAgentCurrent}, Runs: true}, state: CheckBroken, reason: ReasonNotRunning, fix: "ng setup", action: InstallLaunchAgent},
		{name: "one whose ng run ended", found: LaunchAgentFound{State: LaunchAgentState{File: LaunchAgentCurrent, Loaded: true}}, state: CheckBroken, reason: ReasonNotRunning, fix: "ng setup", action: StartLaunchAgent},
		{name: "one ng could not look at is left alone", found: LaunchAgentFound{Problem: "launchctl: not found"}, state: CheckBroken, reason: ReasonCheckFailed},
		{name: "one that could not be installed does not say to run setup again", found: LaunchAgentFound{Failed: "Bootstrap failed"}, state: CheckBroken, reason: ReasonNotRunning},
		{name: "go run from a temporary folder", program: "/private/var/folders/x/T/go-build12/b001/exe/ng", state: CheckBroken, reason: ReasonUnusable, fix: "go build -o <path> ./cmd/ng && <path> setup"},
		{name: "go run from Go's cache", program: "/Users/dev/Library/Caches/go-build/ab/abc-d/ng", state: CheckBroken, reason: ReasonUnusable, fix: "go build -o <path> ./cmd/ng && <path> setup"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wanted := agent
			if tt.program != "" {
				wanted.Program = tt.program
			}

			plan := PlanSetup(SetupSnapshot{LaunchAgent: wanted, LaunchAgentFound: tt.found})

			at := slices.IndexFunc(plan.Checks, func(c Check) bool { return c.Name == "ng run" })
			if at < 0 {
				t.Fatalf("no check of ng run among %+v", plan.Checks)
			}
			check := plan.Checks[at]
			if check.State != tt.state || check.Diagnostic.Reason != tt.reason || check.Diagnostic.Fix != tt.fix {
				t.Errorf("check = %+v, want %q for %q with the fix %q", check, tt.state, tt.reason, tt.fix)
			}
			var planned SetupAction
			for _, action := range plan.Actions {
				if action == InstallLaunchAgent || action == StartLaunchAgent {
					planned = action
				}
			}
			if planned != tt.action {
				t.Errorf("planned %q, want %q", planned, tt.action)
			}
		})
	}
}
