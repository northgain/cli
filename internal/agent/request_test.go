package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// carryOut starts or restarts scratch for lead's request, as an ng run does.
func carryOut(t *testing.T, w *world, action ng.RequestAction) (StartResult, error) {
	t.Helper()
	asked, refused := agenttest.Asked(action).StartRequest()
	if refused != nil {
		t.Fatalf("StartRequest() refused it: %+v", refused)
	}
	return w.start().Run(t.Context(), StartInput{Request: asked})
}

// requestWorld is a world whose hub knows lead, and no worker of its.
func requestWorld() *world {
	w := newWorld()
	w.docker.Standing = ng.RequestStanding{Stands: true}
	return w
}

// workerWorld holds scratch, running, ready and lead's.
func workerWorld() *world {
	w := requestWorld()
	w.docker = agenttest.LeadsWorker()
	return w
}

func changes(calls []string) []string {
	return slices.DeleteFunc(slices.Clone(calls), func(call string) bool { return call == "begin-request" || strings.HasPrefix(call, "check-login") })
}

func TestStart_ForARequestIsItsOrchestratorsBeforeItRunsAndBeginsItsInstruction(t *testing.T) {
	w := requestWorld()

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || result.Failed() || !result.Running {
		t.Fatalf("Run() = %+v, %v, want the worker running", result, err)
	}
	link, boot := slices.Index(w.docker.Calls, "link-worker"), slices.Index(w.docker.Calls, "boot ng-scratch")
	if link < 0 || link > boot {
		t.Errorf("the calls were %q, want the worker linked before it boots", w.docker.Calls)
	}
	if !slices.ContainsFunc(w.docker.Files, func(f ng.AgentFile) bool { return strings.Contains(f.Content, "Fix the build.") }) {
		t.Errorf("the worker's files are %+v, want its instruction in its prompt", w.docker.Files)
	}
	if !toldToBegin(w.docker.Calls) {
		t.Errorf("the calls were %q, want the harness started with the opening", w.docker.Calls)
	}
}

func TestStart_TheSameRequestTwiceMakesOneWorker(t *testing.T) {
	w := requestWorld()
	if _, err := carryOut(t, w, ng.RequestStart); err != nil {
		t.Fatal(err)
	}
	w.docker.Calls = nil

	again, err := carryOut(t, w, ng.RequestStart)

	if err != nil || again.Failed() || again.Created || len(changes(w.docker.Calls)) != 0 {
		t.Errorf("the second run = %+v, %v, calling %q; want it to change nothing", again, err, w.docker.Calls)
	}
}

func TestStart_ForARequestIsLinkedWhenAnotherStartMadeItKnownFirst(t *testing.T) {
	w := requestWorld()
	w.docker.OnCall = func(call string) {
		if call == "create ng-scratch" {
			w.docker.HubKnows = append(w.docker.HubKnows, w.docker.Spec.Agent.HubAgent())
		}
	}

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || result.Failed() || w.docker.Standing.Owner != agenttest.Lead {
		t.Errorf("Run() = %+v, %v with the worker owned by %q; want it lead's", result, err, w.docker.Standing.Owner)
	}
}

func TestStart_AHubThatDropsBeforeTheLinkIsFinishedOnceItIsBack(t *testing.T) {
	w := requestWorld()
	w.docker.LinkErr = errors.New("no such container: ng-hub")

	_, err := carryOut(t, w, ng.RequestStart)
	stood, calls := w.docker.Container, w.docker.Calls
	w.docker.LinkErr, w.docker.Calls = nil, nil
	result, againErr := carryOut(t, w, ng.RequestStart)

	if !errors.Is(err, ErrHubUnreached) || stood != ng.ContainerStopped || slices.Contains(calls, "boot ng-scratch") {
		t.Errorf("the first run ended with %v, its container %q, after %q; want it kept and never run", err, stood, calls)
	}
	if againErr != nil || !result.Running || result.Created || slices.Contains(w.docker.Calls, "create ng-scratch") {
		t.Errorf("the second = %+v, %v after %q; want the same worker finished", result, againErr, w.docker.Calls)
	}
}

func TestStart_AHalfMadeWorkerWhoseOrchestratorIsGoneIsRemoved(t *testing.T) {
	w := requestWorld()
	w.docker.LinkErr = errors.New("no such container: ng-hub")
	if _, err := carryOut(t, w, ng.RequestStart); !errors.Is(err, ErrHubUnreached) {
		t.Fatalf("Run() = %v, want the hub not reached", err)
	}
	w.docker.LinkErr, w.docker.Standing = nil, ng.RequestStanding{}

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || !result.Failed() || w.docker.Container != ng.ContainerMissing {
		t.Errorf("Run() = %+v, %v leaving it %q, want it refused and removed", result, err, w.docker.Container)
	}
}

func TestStart_AHalfMadeWorkerTheUserMovedMeanwhileIsKept(t *testing.T) {
	w := requestWorld()
	w.docker.LinkErr = errors.New("no such container: ng-hub")
	if _, err := carryOut(t, w, ng.RequestStart); !errors.Is(err, ErrHubUnreached) {
		t.Fatalf("Run() = %v, want the hub not reached", err)
	}
	w.docker.LinkErr, w.docker.Standing, w.docker.Calls = nil, ng.RequestStanding{Closed: true}, nil

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || !result.Failed() || !slices.Equal(w.docker.Calls, []string{"begin-request"}) {
		t.Errorf("Run() = %+v, %v after %q, want it refused and the worker left as it is", result, err, w.docker.Calls)
	}
}

func TestStart_AWorkerTheHubWillNotGiveIsRemovedAndNeverRuns(t *testing.T) {
	w := requestWorld()
	w.docker.LinkRefused = true

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || !result.Failed() || w.docker.Container != ng.ContainerMissing || slices.Contains(w.docker.Calls, "boot ng-scratch") {
		t.Errorf("Run() = %+v, %v, leaving %q after %q; want it failed and removed unbooted", result, err, w.docker.Container, w.docker.Calls)
	}
	if why := result.Diagnostics[0]; !strings.Contains(why.Summary, "has another one") || why.Detail != "" {
		t.Errorf("it says %+v, want why in the summary, since a detail is left out once the container is gone", why)
	}
}

func TestStart_ForARequestChangesNothingWhileTheHubDoesNotAnswer(t *testing.T) {
	w := requestWorld()
	w.docker.BeginErr = errors.New("no such container: ng-hub")

	_, err := carryOut(t, w, ng.RequestStart)

	if !errors.Is(err, ErrHubUnreached) || len(changes(w.docker.Calls)) != 0 {
		t.Errorf("Run() = %v after %q, want %v and nothing changed", err, w.docker.Calls, ErrHubUnreached)
	}
}

func TestStart_RestartStopsTheWorkerThenResumesItOnce(t *testing.T) {
	w := workerWorld()

	result, err := carryOut(t, w, ng.RequestRestart)
	first := changes(w.docker.Calls)
	w.docker.Calls = nil
	again, againErr := carryOut(t, w, ng.RequestRestart)

	if err != nil || result.Failed() || !result.Running || first[0] != "stop ng-scratch" || !slices.Contains(first, "boot ng-scratch") {
		t.Errorf("Run() = %+v, %v after %q; want it stopped, then running", result, err, first)
	}
	if againErr != nil || again.Failed() || len(changes(w.docker.Calls)) != 0 {
		t.Errorf("the same request again = %+v, %v after %q; want nothing changed", again, againErr, w.docker.Calls)
	}
}

func TestStart_ARestartCutOffWhileTheHarnessResumesKeepsTheConversation(t *testing.T) {
	for name, after := range map[string]ng.ContainerState{"the worker still up": ng.ContainerRunning, "the worker down with Docker": ng.ContainerStopped} {
		t.Run(name, func(t *testing.T) {
			w := workerWorld()
			w.docker.Harness, w.settings.Held.Ready = agenttest.HangsUnready, 20*time.Millisecond
			if result, err := carryOut(t, w, ng.RequestRestart); err != nil || !result.Failed() {
				t.Fatalf("Run() = %+v, %v, want a harness that is not ready in time", result, err)
			}
			w.docker.Harness, w.docker.Container, w.docker.Runs = agenttest.BecomesReady, after, false
			w.docker.Calls = nil

			result, err := carryOut(t, w, ng.RequestRestart)

			if err != nil || result.Failed() || !slices.Contains(result.Actions, ng.ResumeHarness) || slices.Contains(result.Actions, ng.StartHarness) {
				t.Errorf("Run() = %+v, %v after %q, want the conversation resumed", result, err, w.docker.Calls)
			}
		})
	}
}

func TestStart_AnotherInstructionForAHarnessAlreadyComingUpIsSaidToBeLost(t *testing.T) {
	w := workerWorld()
	w.docker.Status, w.docker.Harness = "", agenttest.HangsUnready
	w.settings.Held.Ready = 20 * time.Millisecond

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || !slices.ContainsFunc(result.Diagnostics, func(d ng.Diagnostic) bool { return d.Summary == ng.MayLackInstruction(result.Agent).Summary }) {
		t.Errorf("Run() = %+v, %v, want a warning that the instruction may not have reached it", result, err)
	}
}

func TestStart_AWarningShowsNoSecretAWorkerMadeItHold(t *testing.T) {
	w := workerWorld()
	w.docker.Env = map[string]string{ng.GitTokenEnv: "gho_s3cretTokenOfTheUser"}
	w.docker.LoginErr = errors.New("warning: trace2: could not open '/nope/gho_s3cretTokenOfTheUser'")

	result, err := carryOut(t, w, ng.RequestRestart)

	if err != nil || len(result.Diagnostics) == 0 || !strings.Contains(result.Diagnostics[0].Detail, "[redacted]") || strings.Contains(result.Diagnostics[0].Detail, "s3cret") {
		t.Errorf("Run() = %+v, %v, want a problem with the token taken out", result.Diagnostics, err)
	}
}

func TestStart_AnErrorShowsNoSecretAWorkerMadeItHold(t *testing.T) {
	w := workerWorld()
	w.docker.Env = map[string]string{ng.GitTokenEnv: "gho_s3cretTokenOfTheUser"}
	w.docker.RunsErr = errors.New("tmux: cannot use /tmp/gho_s3cretTokenOfTheUser")

	_, err := carryOut(t, w, ng.RequestStart)

	if !errors.Is(err, w.docker.RunsErr) || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("Run() = %v, want the token taken out", err)
	}
}

func TestStart_CancelledForARequestLeavesItToBeDoneAgain(t *testing.T) {
	w := requestWorld()
	ctx, cancel := context.WithCancel(t.Context())
	w.docker.OnCall = func(call string) {
		if call == "boot ng-scratch" {
			cancel()
		}
	}
	asked, _ := agenttest.Asked(ng.RequestStart).StartRequest()
	_, err := w.start().Run(ctx, StartInput{Request: asked})
	w.docker.OnCall = nil

	result, againErr := carryOut(t, w, ng.RequestStart)

	if !errors.Is(err, context.Canceled) || againErr != nil || !result.Running {
		t.Errorf("cancelled with %v, then %+v, %v; want the worker running after all", err, result, againErr)
	}
	if w.docker.Standing.Owner != agenttest.Lead {
		t.Errorf("the worker made again is %q's, want it %s's", w.docker.Standing.Owner, agenttest.Lead)
	}
}

func TestStart_ThatFailsShowsNoSecretOfTheAgents(t *testing.T) {
	w := newWorld()
	w.docker.Env = map[string]string{ng.GitTokenEnv: "gho_s3cretTokenOfTheUser"}
	w.docker.BootFails = "ng-boot: cannot reach https://x:gho_s3cretTokenOfTheUser@github.com"

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	detail := result.Diagnostics[len(result.Diagnostics)-1].Detail
	if err != nil || strings.Contains(detail, "s3cret") || !strings.Contains(detail, "[redacted]") {
		t.Errorf("Run() = %q, %v, want the token taken out", detail, err)
	}
}

func TestStop_ForARequestStopsOnlyTheRunItWasAskedAbout(t *testing.T) {
	w := workerWorld()
	request := agenttest.Asked(ng.RequestStop)
	stop := func() EndResult {
		t.Helper()
		result, err := w.stop().Run(t.Context(), StopInput{Target: "scratch", For: &request})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	first := stop()
	stopped := w.docker.Container
	if _, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatal(err)
	}
	again := stop()

	if first.Failed() || len(first.Actions) != 1 || stopped != ng.ContainerStopped {
		t.Errorf("the first stop = %+v leaving it %q, want it stopped", first, stopped)
	}
	if !again.Failed() || len(again.Actions) != 0 || w.docker.Container != ng.ContainerRunning {
		t.Errorf("the same request after the user started it = %+v leaving it %q, want it left running, and said so", again, w.docker.Container)
	}
}
