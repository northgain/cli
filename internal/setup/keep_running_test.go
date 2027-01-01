package setup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func macWith(launchd *ngtest.Launchd) Setup {
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one"}, DefaultHarness: "one"})
	setup.KeepRunning.Launchd, setup.KeepRunning.Locks = launchd, launchd
	return setup
}

func runCheck(t *testing.T, result Result) ng.Check {
	t.Helper()
	at := slices.IndexFunc(result.Checks, func(c ng.Check) bool { return c.Name == "ng run" })
	if at < 0 {
		t.Fatalf("no check of ng run among %v", states(result.Checks))
	}
	return result.Checks[at]
}

func TestSetup_InstallsTheLaunchAgentAndASecondRunChangesNothing(t *testing.T) {
	launchd := &ngtest.Launchd{}
	setup := macWith(launchd)

	result, err := setup.Run(t.Context(), Input{})

	if err != nil || !slices.Equal(result.Applied, []ng.SetupAction{ng.InstallLaunchAgent}) {
		t.Fatalf("Run() applied %v, %v, want the LaunchAgent installed", result.Applied, err)
	}
	if check := runCheck(t, result); check.State != ng.CheckOK || check.Wrote != setup.KeepRunning.LaunchAgent.File {
		t.Errorf("check = %+v, want it ok and saying what it wrote", check)
	}

	again, err := setup.Run(t.Context(), Input{})

	if err != nil || len(again.Applied) != 0 || len(launchd.Calls) != 1 || runCheck(t, again).Wrote != "" {
		t.Errorf("second Run() applied %v, %v after %q, want nothing new", again.Applied, err, launchd.Calls)
	}
}

func TestSetup_StartsAnNgRunThatWasStopped(t *testing.T) {
	launchd := ngtest.KeptGoing()
	launchd.Found.Runs = false

	result, err := macWith(launchd).Run(t.Context(), Input{})

	if err != nil || !slices.Equal(result.Applied, []ng.SetupAction{ng.StartLaunchAgent}) || runCheck(t, result).State != ng.CheckOK {
		t.Errorf("Run() applied %v, %v with the check %+v, want ng run started", result.Applied, err, runCheck(t, result))
	}
}

func TestSetup_CheckReportsTheLaunchAgentAndInstallsNothing(t *testing.T) {
	launchd := &ngtest.Launchd{}

	result, err := macWith(launchd).Run(t.Context(), Input{Check: true})

	if err != nil || len(launchd.Calls) != 0 {
		t.Errorf("Run() = %v, asking launchd for %q, want nothing asked", err, launchd.Calls)
	}
	if left := open(t, result, "ng run missing"); left[0].Diagnostic.Fix != "ng setup" {
		t.Errorf("its fix is %q, want ng setup", left[0].Diagnostic.Fix)
	}
}

func TestSetup_ALaunchAgentAnotherSetupInstalledMeanwhileIsLeftAsItIs(t *testing.T) {
	launchd := &ngtest.Launchd{}
	launchd.WhileWaiting = func() { launchd.Found = ngtest.KeptGoing().Found }

	result, err := macWith(launchd).Run(t.Context(), Input{})

	if err != nil || len(result.Applied) != 0 || len(launchd.Calls) != 0 || launchd.Held {
		t.Errorf("Run() applied %v, %v, asking launchd for %q with the lock held %t, want nothing changed and the lock released", result.Applied, err, launchd.Calls, launchd.Held)
	}
	if check := runCheck(t, result); check.State != ng.CheckOK {
		t.Errorf("check = %+v, want it ok", check)
	}
}

func TestSetup_ALaunchAgentThatCannotBeKeptGoingSaysWhyAndNotToRunSetupAgain(t *testing.T) {
	stopped := ngtest.KeptGoing().Found
	stopped.Runs = false
	tests := []struct {
		name    string
		launchd *ngtest.Launchd
		want    string
		applied []ng.SetupAction
	}{
		{name: "launchd refuses it", launchd: &ngtest.Launchd{Fails: errors.New("launchctl bootstrap: Bootstrap failed: 125")}, want: "Bootstrap failed: 125", applied: []ng.SetupAction{ng.InstallLaunchAgent}},
		{name: "launchd does not start it", launchd: &ngtest.Launchd{Found: stopped, Fails: errors.New("launchctl kickstart: refused")}, want: "launchctl kickstart: refused"},
		{name: "its ng run ends at once", launchd: &ngtest.Launchd{Ends: true}, want: "/home/dev/.local/state/ng/logs/com.northgain.ng.log", applied: []ng.SetupAction{ng.InstallLaunchAgent}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				result, err := macWith(tt.launchd).Run(t.Context(), Input{})

				if err != nil || !slices.Equal(result.Applied, tt.applied) || (runCheck(t, result).Wrote != "") != (tt.applied != nil) {
					t.Fatalf("Run() applied %v, %v with the check %+v, want %v", result.Applied, err, runCheck(t, result), tt.applied)
				}
				if found := open(t, result, "ng run broken")[0].Diagnostic; !strings.Contains(found.Detail, tt.want) || found.Fix != "" {
					t.Errorf("diagnostic = %+v, want it to say %q with no fix", found, tt.want)
				}
			})
		})
	}
}

func TestSetup_ALaunchdThatCannotBeAskedIsAFailedCheck(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "an error is said as it is", err: errors.New("permission denied"), want: "permission denied"},
		{name: "no answer in time is said so", err: context.DeadlineExceeded, want: "launchd gave no answer after 10s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			launchd := &ngtest.Launchd{FindErr: tt.err}

			result, err := macWith(launchd).Run(t.Context(), Input{})

			if err != nil || len(launchd.Calls) != 0 {
				t.Errorf("Run() = %v, asking launchd for %q, want nothing changed", err, launchd.Calls)
			}
			if found := open(t, result, "ng run broken")[0].Diagnostic; found.Reason != ng.ReasonCheckFailed || found.Detail != tt.want {
				t.Errorf("diagnostic = %+v, want %s: %s", found, ng.ReasonCheckFailed, tt.want)
			}
		})
	}
}
