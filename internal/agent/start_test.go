package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// scratchRequest asks for an agent on a name that clones nothing.
func scratchRequest() ng.StartRequest {
	return ng.StartRequest{Target: "scratch", Kind: "worker", Repos: ng.RepoChoice{Pick: ng.ReposNone}}
}

type world struct {
	docker   *agenttest.Docker
	settings agenttest.Settings
	kinds    agenttest.Kinds
	keychain agenttest.Keychain
	locks    *agenttest.Locks
	tracker  *agenttest.Tracker
	tokens   *agenttest.Tokens
	apps     agenttest.Apps
	hubs     *agenttest.Hubs
	stops    *agenttest.UserStops
}

func newWorld() *world {
	return &world{
		docker:   &agenttest.Docker{},
		settings: agenttest.AddedSettings(),
		kinds:    agenttest.Kinds{"worker": {Prompt: "You are a worker.\n"}},
		keychain: agenttest.Keychain{"fake.acme": "tok-s3cret"},
		locks:    &agenttest.Locks{},
		tracker:  agenttest.TicketTracker(),
		tokens:   &agenttest.Tokens{},
		apps:     agenttest.Apps{},
		hubs:     agenttest.HubUp(agenttest.Hub()),
		stops:    &agenttest.UserStops{},
	}
}

const mirrorsDir = agenttest.MirrorsDir

// rootKind is the pathspecs of the worker's files in a repo's root .ng, as one read names them, and rootDockerfile the one only a new agent's start adds.
const rootKind = ":(literal).ng/agents/worker/agent.toml :(literal).ng/agents/worker/prompt.md"

const rootDockerfile = " :(literal).ng/agents/worker/Dockerfile"

func readApps(mirror string) string {
	return "read " + mirror + " " + ng.AppPathspec
}

// setIdentity is the call that gives the agent on api-42 the name and email agenttest.Identity says this Mac's git has.
const setIdentity = "set-git-identity ng-api-42 Dev <dev@example.com>"

func monorepo() ng.Repo {
	return agenttest.Monorepo()
}

func ticketRequest() ng.StartRequest {
	return ng.StartRequest{Target: "api-42", Kind: "worker"}
}

// toldToBegin reports whether a harness was started with ng's opening.
func toldToBegin(calls []string) bool {
	return slices.ContainsFunc(calls, func(call string) bool {
		return strings.HasPrefix(call, "start-harness ") && strings.Contains(call, ng.Opening())
	})
}

// ready is a world's Docker holding scratch, running and ready.
func ready() *agenttest.Docker {
	docker := agenttest.Ready(agenttest.Scratch())
	return &docker
}

func (w *world) start() Start {
	return Start{
		Settings: w.settings, Kinds: w.kinds, Keychain: w.keychain, Locks: w.locks,
		Base: agenttest.Base(), Images: w.docker, Docker: w.docker, Containers: w.docker, Sandbox: w.docker, Status: w.docker, Requests: w.docker, Secrets: w.docker,
		Reservations: w.locks, UserStops: w.stops,
		Harnesses: []ng.Harness{ngtest.Harness{}},
		Tickets:   Tickets{Mirrors: Mirrors{Git: w.tracker, Locks: w.tracker, Dir: mirrorsDir}, Files: w.tracker, Trackers: w.tracker, Seeds: w.tracker, Tokens: w.tokens},
		Apps:      w.apps,
		Hubs:      Hubs{Hub: agenttest.Hub(), Locks: w.hubs, Images: w.hubs, Containers: w.hubs, Store: w.hubs, Networks: w.docker, Members: w.docker},
		HubTokens: agenttest.HubTokens{},
		Poll:      time.Millisecond,
	}
}

type recorder struct {
	events []string
}

func (r *recorder) Planned(plan ng.StartPlan) {
	r.events = append(r.events, "planned "+plan.Agent.Target)
}
func (r *recorder) Picked(pick ng.KindPick)     { r.events = append(r.events, "picked "+pick.Kind) }
func (r *recorder) Began(action ng.StartAction) { r.events = append(r.events, "began "+string(action)) }
func (r *recorder) Output(line string)          { r.events = append(r.events, "  "+line) }
func (r *recorder) Ended(action ng.StartAction) { r.events = append(r.events, "ended "+string(action)) }

func TestStart_FreshStartRunsThePlanInOrder(t *testing.T) {
	w := newWorld()
	progress := &recorder{}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest(), Progress: progress})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	wantCalls := []string{
		"build ng-base", "remove-older ng-base", "create-network ng-hub-network", "create ng-scratch", "join-hub scratch", "boot ng-scratch",
		"write-home ng-scratch /home/agent/scratch", "clear-status ng-scratch",
		"start-harness ng-scratch /home/agent/scratch fake --model small", "check-login ng-scratch acme",
	}
	if !slices.Equal(w.docker.Calls, wantCalls) {
		t.Errorf("calls = %q,\nwant %q", w.docker.Calls, wantCalls)
	}
	wantAgent := agenttest.Scratch()
	wantAgent.StashKey = ng.KeyStash
	if !reflect.DeepEqual(result.Agent, wantAgent) || !result.Created {
		t.Errorf("result = %+v, want %+v created", result, wantAgent)
	}
	wantEvents := []string{
		"planned scratch",
		"began build-base-image", "  #1 building ng-base", "ended build-base-image",
		"began create-network", "ended create-network",
		"began create-container", "ended create-container",
		"began sync-hub", "ended sync-hub",
		"began start-container", "  ng-boot: applying the firewall", "  ng-boot: the sandbox is sealed", "ended start-container",
		"began start-harness", "ended start-harness",
		"began wait-for-ready", "ended wait-for-ready",
		"began check-login", "ended check-login",
	}
	if !slices.Equal(progress.events, wantEvents) {
		t.Errorf("progress = %q,\nwant %q", progress.events, wantEvents)
	}
	if w.locks.Released != 1 {
		t.Errorf("the lock was released %d times, want once", w.locks.Released)
	}
}

func TestStart_NewContainerHoldsTheLimitsTheImageAndTheLoginByItsVariable(t *testing.T) {
	w := newWorld()

	if _, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	spec := w.docker.Spec
	if want := agenttest.Base().Tag(); spec.Image != want || spec.Memory != "4g" || spec.PIDs != 1024 {
		t.Errorf("spec = %+v, want %s with 4g and 1024 processes", spec, want)
	}
	if login := spec.Logins["ACME_TOKEN"]; len(spec.Logins) != 1 || login.Reveal() != "tok-s3cret" {
		t.Errorf("logins = %v, want the acme login in ACME_TOKEN alone", spec.Logins)
	}
	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "You are a worker.\n"}}; !slices.Equal(w.docker.Files, want) {
		t.Errorf("files = %+v, want the kind's prompt", w.docker.Files)
	}
}

func TestStart_SecondRunChangesNothingAndChecksTheLoginAgain(t *testing.T) {
	w := newWorld()
	if _, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	w.docker.Calls = nil
	w.docker.Replies = map[string]ng.LoginReply{"acme": {Status: 401}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || !result.Failed() || result.Created || !slices.Equal(result.Actions, []ng.StartAction{ng.CheckLogin}) {
		t.Errorf("second Run() = %+v, %v, want only the login checked, and its refusal reported", result, err)
	}
	if want := []string{"check-login ng-scratch acme"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("second run called %q, want %q", w.docker.Calls, want)
	}
}

func TestStart_StoppedAgentResumesItsHarnessAndWritesNothing(t *testing.T) {
	w := newWorld()
	stopped(w.docker, string(ng.HarnessReady))

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || result.Created {
		t.Fatalf("Run() = %+v, %v, want it resumed", result, err)
	}
	want := []string{"boot ng-scratch", "clear-status ng-scratch", "start-harness ng-scratch /home/agent/scratch fake --continue", "check-login ng-scratch acme"}
	if !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %q, want %q", w.docker.Calls, want)
	}
}

func TestStart_HarnessRunsWithTheArgsAndEnvTheSettingsHoldNow(t *testing.T) {
	tests := []struct {
		name  string
		setUp func(docker *agenttest.Docker)
		want  string
	}{
		{name: "a new agent", setUp: func(*agenttest.Docker) {}, want: "start-harness ng-scratch /home/agent/scratch SOME_VAR=on fake --model small --verbose"},
		{name: "a stopped agent", setUp: func(docker *agenttest.Docker) { stopped(docker, string(ng.HarnessReady)) }, want: "start-harness ng-scratch /home/agent/scratch SOME_VAR=on fake --continue --verbose"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.settings.Held.Harness["fake"] = ng.HarnessSettings{DefaultModel: "small", Args: []string{"--verbose"}, Env: map[string]string{"SOME_VAR": "on"}}
			tt.setUp(w.docker)

			result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

			if err != nil || result.Failed() {
				t.Fatalf("Run() = %+v, %v, want it started", result, err)
			}
			if !slices.Contains(w.docker.Calls, tt.want) {
				t.Errorf("calls = %q, want %q among them", w.docker.Calls, tt.want)
			}
		})
	}
}

func TestStart_TheSettingsEnvWinsOverTheEnvOfTheHarnesssLaunch(t *testing.T) {
	w := newWorld()
	w.settings.Held.Harness["fake"] = ng.HarnessSettings{DefaultModel: "small", Env: map[string]string{"ASK": "1"}}
	start := w.start()
	start.Harnesses = []ng.Harness{ngtest.Harness{Env: map[string]string{"ASK": "0", "QUIET": "1"}}}

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := "start-harness ng-scratch /home/agent/scratch ASK=1 QUIET=1 fake --model small"; !slices.Contains(w.docker.Calls, want) {
		t.Errorf("calls = %q, want %q among them", w.docker.Calls, want)
	}
}

func TestStart_EnvThatSetsALoginsVariableIsRefusedBeforeAnythingChanges(t *testing.T) {
	w := newWorld()
	w.settings.Held.Harness["fake"] = ng.HarnessSettings{DefaultModel: "small", Env: map[string]string{"ACME_TOKEN": "tok-old"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || !result.Failed() || result.Diagnostics[0].Summary != "The env of fake sets ACME_TOKEN, which a login travels in" {
		t.Errorf("Run() = %+v, %v, want the login's variable refused", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want none", w.docker.Calls)
	}
}

func TestStart_RunningAgentWhoseHarnessComesUpIsNotStartedTwice(t *testing.T) {
	w := newWorld()
	agent := agenttest.Scratch()
	w.docker.ImageThere, w.docker.NetworkThere = true, true
	w.docker.Container, w.docker.Labels, w.docker.Runs, w.docker.HubKnows = ng.ContainerRunning, agent.Labels(), true, agenttest.KnownTo(agent)
	start := w.start()
	start.Status = readyAfter{Docker: w.docker, polls: new(int)}

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it ready", result, err)
	}
	if want := []string{"check-login ng-scratch acme"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %q, want the running harness left alone and only its login checked", w.docker.Calls)
	}
}

// readyAfter is a harness that is coming up, and writes ready on the second look.
type readyAfter struct {
	*agenttest.Docker
	polls *int
}

func (r readyAfter) AgentStatus(ctx context.Context, container string) (ng.AgentStatus, error) {
	if *r.polls++; *r.polls > 2 {
		r.Status = string(ng.HarnessReady)
	}
	return r.Docker.AgentStatus(ctx, container) //nolint:wrapcheck // a fake passes its own answer on
}

func TestStart_ReadyTimeoutKeepsTheContainerAndShowsTheHarnessScreen(t *testing.T) {
	w := newWorld()
	w.docker.Harness, w.docker.Shown = agenttest.HangsUnready, "Do you trust this folder?\x1b]0;owned\x07\n> Yes"
	w.settings.Held.Ready = 20 * time.Millisecond

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  "fake was not ready after 0 s",
		Detail:   "Do you trust this folder?]0;owned\n> Yes",
		Fix:      "ng rm scratch",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
	}
	if w.docker.Container != ng.ContainerRunning || slices.Contains(w.docker.Calls, "remove ng-scratch") {
		t.Errorf("container is %q after %q, want it kept", w.docker.Container, w.docker.Calls)
	}
}

func TestStart_HarnessThatQuitsBeforeReadyFailsAtOnce(t *testing.T) {
	w := newWorld()
	w.docker.Harness = agenttest.Quits

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  "fake quit before it was ready",
		Detail:   "its tmux session ended, so ng-scratch stopped",
		Fix:      "ng rm scratch",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
	}
}

func TestStart_BootThatStopsBeforeTheSealFailsWithItsLastLineAndKeepsTheContainer(t *testing.T) {
	w := newWorld()
	w.docker.BootFails = "ng-boot: the firewall does not block 192.168.0.1, refusing to start."

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  "The sandbox of worker scratch stopped before it was sealed",
		Detail:   "ng-boot: the firewall does not block 192.168.0.1, refusing to start.",
		Fix:      "ng rm scratch",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
	}
	if last := w.docker.Calls[len(w.docker.Calls)-1]; last != "boot ng-scratch" || w.docker.Container == ng.ContainerMissing {
		t.Errorf("calls = %q, want the run to stop at boot and keep the container", w.docker.Calls)
	}
}

func TestStart_CancelledRemovesOnlyAContainerItPlannedToCreateAndMade(t *testing.T) {
	tests := []struct {
		name       string
		stopped    bool
		cancelAt   string
		wantRemove bool
	}{
		{name: "a new agent's container is removed", cancelAt: "boot", wantRemove: true},
		{name: "a resumed agent's container is kept", stopped: true, cancelAt: "boot"},
		{name: "a cancel before the container is made removes nothing, whatever else is named like it", cancelAt: "build"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if tt.stopped {
				stopped(w.docker, "")
			}
			ctx, cancel := context.WithCancel(t.Context())
			w.docker.OnCall = func(call string) {
				if strings.HasPrefix(call, tt.cancelAt) {
					cancel()
				}
			}
			w.docker.BootFails = "killed"

			_, err := w.start().Run(ctx, StartInput{Request: scratchRequest()})

			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run() = %v, want it cancelled", err)
			}
			if removed := slices.Contains(w.docker.Calls, "remove ng-scratch"); removed != tt.wantRemove {
				t.Errorf("calls = %q, want removed %t", w.docker.Calls, tt.wantRemove)
			}
		})
	}
}

func TestStart_CancelAfterTheHarnessCameUpKeepsTheAgent(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(t.Context())
	start := w.start()
	start.Status = cancelOnReady{Docker: w.docker, cancel: cancel}

	result, err := start.Run(ctx, StartInput{Request: scratchRequest()})

	if !errors.Is(err, context.Canceled) || result.Failed() || slices.Contains(w.docker.Calls, "remove ng-scratch") {
		t.Errorf("Run() = %+v, %v after %q, want it cancelled and the started agent kept", result, err, w.docker.Calls)
	}
}

// cancelOnReady is Ctrl-C pressed the moment the harness says it is ready.
type cancelOnReady struct {
	*agenttest.Docker
	cancel context.CancelFunc
}

func (c cancelOnReady) AgentStatus(ctx context.Context, container string) (ng.AgentStatus, error) {
	status, err := c.Docker.AgentStatus(ctx, container)
	if status.Harness == string(ng.HarnessReady) {
		c.cancel()
	}
	return status, err //nolint:wrapcheck // a fake passes its own answer on
}

func TestStart_CancelledStartWhoseContainerCannotBeRemovedSaysItHoldsALogin(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(t.Context())
	w.docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "boot") {
			cancel()
		}
	}
	w.docker.BootFails, w.docker.RemoveErr = "killed", errors.New("remove ng-scratch: the daemon did not answer")

	result, err := w.start().Run(ctx, StartInput{Request: scratchRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "The container of worker scratch may still be there, holding a login",
		Detail:   "remove ng-scratch: the daemon did not answer",
		Fix:      "ng rm scratch",
	}
	if !errors.Is(err, context.Canceled) || !slices.Contains(result.Diagnostics, want) {
		t.Errorf("Run() = %+v, %v, want it cancelled with %+v", result.Diagnostics, err, want)
	}
}

func TestStart_ResumingNeedsNoKindFolder(t *testing.T) {
	w := newWorld()
	stopped(w.docker, string(ng.HarnessReady))
	w.kinds = agenttest.Kinds{}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Errorf("Run() = %+v, %v, want it resumed though its kind's folder is gone", result, err)
	}
}

func TestStart_RerunAfterAStartThatStoppedEarlyWritesTheAgentsFiles(t *testing.T) {
	w := newWorld()
	stopped(w.docker, "")

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	want := []string{
		"boot ng-scratch", "write-home ng-scratch /home/agent/scratch", "clear-status ng-scratch",
		"start-harness ng-scratch /home/agent/scratch fake --model small", "check-login ng-scratch acme",
	}
	if err != nil || result.Failed() || !slices.Equal(w.docker.Calls, want) {
		t.Errorf("Run() = %+v, %v after %q, want %q", result, err, w.docker.Calls, want)
	}
}

func TestStart_BootNotSealedInTimeKeepsTheContainer(t *testing.T) {
	w := newWorld()
	w.docker.BootHangs = true
	start := w.start()
	start.BootLimit = 10 * time.Millisecond

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  "The sandbox of worker scratch was not sealed after 0 s",
		Detail:   "ng-boot: applying the firewall",
		Fix:      "ng rm scratch",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
	}
}

func TestStart_FailingToResumeAnAgentSaysToStartItAgainNotToRemoveIt(t *testing.T) {
	w := newWorld()
	stopped(w.docker, string(ng.HarnessReady))
	w.docker.BootFails = "ng-boot: it has no name server, refusing to start."

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Fix != "ng start worker scratch" {
		t.Errorf("Run() = %+v, %v, want the fix to start it again", result.Diagnostics, err)
	}
}

// stopped makes the agent's container there and stopped, with the harness's status as given.
func stopped(docker *agenttest.Docker, status string) {
	agent := agenttest.Scratch()
	docker.ImageThere, docker.NetworkThere = true, true
	docker.Container, docker.Labels, docker.Status, docker.HubKnows = ng.ContainerStopped, agent.Labels(), status, agenttest.KnownTo(agent)
}

func TestStart_AMalformedLoginRefusesBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.keychain = agenttest.Keychain{"fake.acme": "not-a-token"}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonNotAuthenticated || !result.Failed() {
		t.Errorf("Run() = %+v, %v, want one NotAuthenticated error", result.Diagnostics, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_AMalformedLoginBesideAGoodOneWarnsAndStartsWithTheGoodOne(t *testing.T) {
	w := newWorld()
	w.keychain = agenttest.Keychain{"fake.acme": "tok-s3cret", "fake.zeta": "not-a-token"}
	start := w.start()
	start.Harnesses = []ng.Harness{ngtest.Harness{ProviderIDs: []string{"acme", "zeta"}}}

	result, err := start.Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || !result.Running {
		t.Fatalf("Run() = %+v, %v, want the agent running", result, err)
	}
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Severity != ng.SeverityWarning || result.Diagnostics[0].Reason != ng.ReasonNotAuthenticated {
		t.Errorf("diagnostics = %+v, want one NotAuthenticated warning", result.Diagnostics)
	}
	if login := w.docker.Spec.Logins["ACME_TOKEN"]; len(w.docker.Spec.Logins) != 1 || login.Reveal() != "tok-s3cret" {
		t.Errorf("logins = %v, want the acme login alone", w.docker.Spec.Logins)
	}
}

func TestStart_RemoveOlderFailingWarnsAndStartsAnyway(t *testing.T) {
	w := newWorld()
	w.docker.RemoveOlderErr = errors.New("remove ng-base:old: image is in use")

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() || w.docker.Status != string(ng.HarnessReady) {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	want := []ng.Diagnostic{{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "Older ng-base images could not all be removed",
		Detail:   "remove ng-base:old: image is in use",
	}}
	if !slices.Equal(result.Diagnostics, want) {
		t.Errorf("diagnostics = %+v, want %+v", result.Diagnostics, want)
	}
}

func TestStart_LockHeldByAnotherNgChangesNothing(t *testing.T) {
	w := newWorld()
	w.locks.Held = "scratch"

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Summary != "Another ng is already changing scratch" {
		t.Errorf("Run() = %+v, %v, want it refused as busy", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing", w.docker.Calls)
	}
}

func TestStart_UnknownKindIsANameErrorListingTheKinds(t *testing.T) {
	w := newWorld()
	w.kinds["griller"] = agenttest.Kind{Prompt: "Grill.\n"}

	_, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "writer", Repos: ng.RepoChoice{Pick: ng.ReposNone}}})

	want := ng.NameError{
		What: "a kind", Name: "writer", Valid: []string{"griller", "worker"},
		Looked: []string{"/home/dev/.config/ng/agents/writer/", "the kinds built into ng"},
	}
	var got ng.NameError
	if !errors.As(err, &got) || got.Error() != want.Error() {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func TestStart_NoSettingsFileSaysToRunSetup(t *testing.T) {
	w := newWorld()
	w.settings = agenttest.Settings{Held: ng.AgentSettings{File: ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml"}}}

	_, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err == nil || err.Error() != "/home/dev/.config/ng/config.toml does not exist: run ng setup" {
		t.Errorf("err = %v, want it to say to run ng setup", err)
	}
}

func TestStart_RefusedPlanChangesNothing(t *testing.T) {
	w := newWorld()
	w.docker.Arch = "amd64"

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Summary != "ng runs agents on Apple silicon only" {
		t.Errorf("Run() = %+v, %v, want it refused", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing", w.docker.Calls)
	}
}

func TestStart_LoginCheck(t *testing.T) {
	tests := []struct {
		name       string
		reply      ng.LoginReply
		err        error
		wantFailed bool
		wantReason ng.Reason
	}{
		{name: "a refused login fails the start", reply: ng.LoginReply{Status: 401}, wantFailed: true, wantReason: ng.ReasonNotAuthenticated},
		{name: "a provider that cannot be reached only warns", reply: ng.LoginReply{Saw: "curl: (6) Could not resolve host"}, wantReason: ng.ReasonCheckFailed},
		{name: "a check that cannot run only warns", err: errors.New("check the acme login in ng-scratch: curl wrote something other than a status"), wantReason: ng.ReasonCheckFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker.Replies, w.docker.LoginErr = map[string]ng.LoginReply{"acme": tt.reply}, tt.err

			result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

			if err != nil || result.Failed() != tt.wantFailed || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != tt.wantReason {
				t.Fatalf("Run() = %+v, %v, want failed %t with one %s", result, err, tt.wantFailed, tt.wantReason)
			}
			if !result.Running || slices.Contains(w.docker.Calls, "remove ng-scratch") || slices.Contains(w.docker.Calls, "stop ng-scratch") {
				t.Errorf("Run() = %+v after %q, want the agent kept running", result, w.docker.Calls)
			}
		})
	}
}

func TestStart_KindWithItsOwnDockerfileRunsOnItsOwnImageAndASecondKindStartBuildsNothing(t *testing.T) {
	w := newWorld()
	w.kinds["worker"] = agenttest.Kind{Prompt: "You are a worker.\n", Dockerfile: "ARG BASE\nFROM ${BASE}\nRUN apt-get install -y pandoc\n"}
	w.docker.ImageThere, w.docker.NetworkThere = true, true

	if _, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	built := w.docker.Calls
	w.docker.Container, w.docker.Calls = ng.ContainerMissing, nil
	if _, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "other", Kind: "worker"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	files, err := w.kinds.KindFolder(t.Context(), "worker")
	if err != nil {
		t.Fatal(err)
	}
	image, _ := ng.KindImage("worker", ng.KindFile{}, files, agenttest.Base())
	if want := []string{"build ng-kind-worker", "remove-older ng-kind-worker", "create ng-scratch"}; !slices.Equal(built[:3], want) {
		t.Errorf("calls = %q, want them to start %q", built, want)
	}
	if w.docker.Spec.Image != image.Tag() {
		t.Errorf("the container is made from %s, want the kind's own %s", w.docker.Spec.Image, image.Tag())
	}
	if slices.ContainsFunc(w.docker.Calls, func(call string) bool { return strings.HasPrefix(call, "build") }) {
		t.Errorf("a second agent of the kind built again: %q", w.docker.Calls)
	}
}

func TestStart_KindDockerfileNgCannotBuildOnIsRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.kinds["worker"] = agenttest.Kind{Prompt: "You are a worker.\n", Dockerfile: "FROM debian\n"}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Summary != "ng cannot use /home/dev/.config/ng/agents/worker/Dockerfile" {
		t.Errorf("Run() = %+v, %v, want the Dockerfile refused", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing", w.docker.Calls)
	}
}

func TestStart_StoppedAgentResumesOnItsOwnImageWhateverItsKindsDockerfileSaysNow(t *testing.T) {
	w := newWorld()
	w.kinds["worker"] = agenttest.Kind{Prompt: "You are a worker.\n", Dockerfile: "FROM debian\n"}
	stopped(w.docker, string(ng.HarnessReady))

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it resumed", result, err)
	}
	if slices.ContainsFunc(w.docker.Calls, func(call string) bool { return strings.HasPrefix(call, "build") }) {
		t.Errorf("a resumed agent built an image: %q", w.docker.Calls)
	}
}

func TestStart_KindImageRemovedAfterTheSnapshotIsBuiltAgainBeforeTheContainer(t *testing.T) {
	w := newWorld()
	w.kinds["worker"] = agenttest.Kind{Prompt: "You are a worker.\n", Dockerfile: "ARG BASE\nFROM ${BASE}\nRUN true\n"}
	w.docker.ImageThere, w.docker.KindImageThere, w.docker.NetworkThere = true, true, true
	start := w.start()
	start.Images = removedAfterSnapshot{Docker: w.docker, looks: new(int)}

	if _, err := start.Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if want := []string{"build ng-kind-worker", "create ng-scratch"}; !slices.Equal(w.docker.Calls[:2], want) {
		t.Errorf("calls = %q, want them to start %q", w.docker.Calls, want)
	}
}

// removedAfterSnapshot is a kind image another start removes as older after this one's snapshot saw it.
type removedAfterSnapshot struct {
	*agenttest.Docker
	looks *int
}

func (r removedAfterSnapshot) ImageExists(ctx context.Context, image ng.Image) (bool, error) {
	if *r.looks++; image.Repository != ng.BaseRepository && *r.looks > 2 {
		r.KindImageThere = false
	}
	return r.Docker.ImageExists(ctx, image) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func TestStart_AMissingLoginTheModelNeedsRefusesBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	start := w.start()
	start.Harnesses = []ng.Harness{ngtest.Harness{ProviderIDs: []string{"acme", "zeta"}}}
	request := scratchRequest()
	request.Model = "zeta/large"

	result, err := start.Run(t.Context(), StartInput{Request: request})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonNotAuthenticated || !result.Failed() {
		t.Errorf("Run() = %+v, %v, want one NotAuthenticated error", result.Diagnostics, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_OnATicketGetsItBeforeAnythingAndTellsTheTrackerOnceReady(t *testing.T) {
	w := newWorld()
	progress := &recorder{}
	w.tracker.OnCall = func(call string) {
		if call == "get fake api-42" && len(w.docker.Calls) > 0 {
			t.Errorf("get ran after %q", w.docker.Calls)
		}
	}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest(), Progress: progress})

	if err != nil || result.Failed() || !result.Created {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if !result.Agent.OnTicket || w.docker.Labels["ng.ticket"] != "1" {
		t.Errorf("agent = %+v labelled %v, want it on its ticket", result.Agent, w.docker.Labels)
	}
	mirror := monorepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mirror, "read " + mirror, "get fake api-42", readApps(mirror), "read " + mirror + " " + rootKind + rootDockerfile, "start fake api-42"}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("tracker calls = %q, want %q", w.tracker.Calls, want)
	}
	if events := progress.events; events[len(events)-1] != "ended start-ticket" || !slices.Contains(events, "ended check-login") {
		t.Errorf("progress = %q, want start-ticket last, after the login check", events)
	}
}

func TestStart_SecondRunOnATicketLeavesTheTrackerAndTheMirrorsAlone(t *testing.T) {
	w := newWorld()
	if _, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	w.docker.Calls, w.tracker.Calls = nil, nil

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Equal(result.Actions, []ng.StartAction{ng.SetGitIdentity, ng.CheckLogin}) {
		t.Errorf("second Run() = %+v, %v, want the git identity set again and the login checked", result, err)
	}
	if len(w.tracker.Calls) != 0 || !slices.Equal(w.docker.Calls, []string{setIdentity, "check-login ng-api-42 acme"}) {
		t.Errorf("second run called %q and %q, want the git identity set again and the login checked", w.tracker.Calls, w.docker.Calls)
	}
}

func TestStart_ATicketsPrefixInARepoIsReadAfterItsMirrorIsFetched(t *testing.T) {
	w := newWorld()
	repo := monorepo()
	inRepo := ng.TrackerFile{Tracker: "fake", Repo: repo, Path: ".ng/trackers/fake/api.toml", Level: ng.TrackerInRoot, Prefix: "api"}
	w.tracker.OnMac, w.tracker.InRepos = nil, map[string][]ng.TrackerFile{repo.Name: {inRepo}}
	w.tracker.Origins = map[string]string{repo.Mirror(mirrorsDir): "git@github.com:northgain/monorepo.git"}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	mirror := repo.Mirror(mirrorsDir)
	want := []string{"fetch " + mirror, "read " + mirror, "get fake api-42", readApps(mirror), "read " + mirror + " " + rootKind + rootDockerfile, "start fake api-42"}
	if !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("tracker calls = %q, want %q", w.tracker.Calls, want)
	}
}

func TestStart_AMirrorThatCannotBeFetchedIsReadAsLastFetchedWithAWarning(t *testing.T) {
	w := newWorld()
	repo := monorepo()
	w.tracker.FetchErr = errors.New("git fetch: could not read from remote\x1b[2J")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "github.com/northgain/monorepo could not be fetched, so its tracker files are read as last fetched",
		Detail:   "git fetch: could not read from remote[2J",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it started with %+v", result, err, want)
	}
	if !slices.Contains(w.tracker.Calls, "read "+repo.Mirror(mirrorsDir)) {
		t.Errorf("tracker calls = %q, want the mirror read", w.tracker.Calls)
	}
}

func TestStart_ATicketTheTrackerCannotGetIsRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.tracker.GetErr = errors.New("fake get api-42: no such issue\x1b]0;owned\x07")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "fake could not get api-42",
		Detail:   "fake get api-42: no such issue]0;owned",
		Fix:      "check api-42 exists, and the settings in /home/dev/.config/ng/trackers/fake/api.toml",
	}
	if err != nil || result.Created || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v and nothing created", result, err, want)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want none", w.docker.Calls)
	}
}

func TestStart_ATicketWhoseTrackerIsNotInstalledSaysToInstallIt(t *testing.T) {
	w := newWorld()
	w.tracker.GetErr = fmt.Errorf("fake get api-42: %w: no script", ng.ErrTrackerNotInstalled)

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotFound,
		Summary:  "the fake tracker is not installed on this Mac",
		Detail:   "fake get api-42: the tracker is not installed: no script",
		Fix:      "ng setup, then Install tracker",
	}
	if err != nil || result.Created || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v and nothing created", result, err, want)
	}
}

func TestStart_ATrackerThatCannotBeToldWorkBeganOnlyWarnsAndRecordsNothing(t *testing.T) {
	w := newWorld()
	w.tracker.StartErr = errors.New("fake start api-42: rate limited")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "worker api-42 is running, but fake was not told work on api-42 has begun",
		Detail:   "fake start api-42: rate limited",
		Fix:      "ng start worker api-42 tells it again",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it running with %+v", result, err, want)
	}
	if w.docker.TicketStarted {
		t.Error("ticket recorded as started, want the next start to tell the tracker")
	}
}

func TestStart_ATrackerNotInstalledWhenToldWorkBeganWarnsToInstallIt(t *testing.T) {
	w := newWorld()
	w.tracker.StartErr = fmt.Errorf("fake start api-42: %w: no script", ng.ErrTrackerNotInstalled)

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotFound,
		Summary:  "worker api-42 is running, but fake was not told work on api-42 has begun",
		Detail:   "fake start api-42: the tracker is not installed: no script",
		Fix:      "ng setup, then Install tracker, then ng start worker api-42",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it running with %+v", result, err, want)
	}
}

// outdatedFake is the warning that the fake tracker's script on this Mac is outdated, worded as internal/ng words it.
func outdatedFake() ng.Diagnostic {
	seed, _ := ng.FindSeed(ng.TrackerSeeds(agenttest.OutdatedSeed()), "fake")
	return *ng.TrackerOutdated(&seed)
}

func TestStart_AnOutdatedTrackerWarnsOnceAndTheAgentStarts(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{outdatedFake()}) {
		t.Errorf("Run() = %+v, %v, want it running with %+v", result, err, outdatedFake())
	}
	if !slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("tracker calls = %q, want the tracker told work began", w.tracker.Calls)
	}
}

func TestStart_SecondRunWithAnOutdatedTrackerRunsNoScriptAndWarnsOfNone(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()
	if _, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	w.docker.Calls, w.tracker.Calls = nil, nil

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || len(result.Diagnostics) != 0 || len(w.tracker.Calls) != 0 {
		t.Errorf("second Run() = %+v, %v with tracker calls %q, want no script run and no warning", result, err, w.tracker.Calls)
	}
}

func TestStart_AnOutdatedTrackerThatCannotGetTheTicketStillWarnsItIsOutdated(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()
	w.tracker.GetErr = errors.New("fake get api-42: no such issue")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || !result.Failed() || len(result.Diagnostics) != 2 || result.Diagnostics[0] != outdatedFake() {
		t.Errorf("Run() = %+v, %v, want the outdated warning, then the refusal", result.Diagnostics, err)
	}
}

func TestStart_AReadyAgentWhoseOutdatedTrackerWasNeverToldWarnsOnceWithoutGettingTheTicket(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()
	agent := agenttest.Joined(ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true})
	w.docker.Container, w.docker.Labels, w.docker.Status, w.docker.Runs = ng.ContainerRunning, agent.Labels(), string(ng.HarnessReady), true
	w.docker.HubKnows = agenttest.KnownTo(agent)

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Equal(result.Diagnostics, []ng.Diagnostic{outdatedFake()}) {
		t.Errorf("Run() = %+v, %v, want %+v once", result, err, outdatedFake())
	}
	if slices.Contains(w.tracker.Calls, "get fake api-42") || !slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("tracker calls = %q, want the tracker told and the ticket not got", w.tracker.Calls)
	}
}

func TestStart_AReadyAgentWhoseLoginIsRefusedRunsNoScriptAndWarnsOfNoOutdatedTracker(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()
	agent := agenttest.Joined(ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true})
	w.docker.Container, w.docker.Labels, w.docker.Status, w.docker.Runs = ng.ContainerRunning, agent.Labels(), string(ng.HarnessReady), true
	w.docker.Replies = map[string]ng.LoginReply{"acme": {Status: 401}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || !result.Failed() || slices.Contains(result.Diagnostics, outdatedFake()) {
		t.Errorf("Run() = %+v, %v, want the login refused and no outdated tracker warned of", result.Diagnostics, err)
	}
	if slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("tracker calls = %q, want no script run", w.tracker.Calls)
	}
}

func TestStart_TrackerFilesNgShipsThatCannotBeCheckedOnlyWarn(t *testing.T) {
	w := newWorld()
	w.tracker.SeedsErr = errors.New("find the files ng ships in trackers: permission denied")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "ng could not check whether the trackers it ships are outdated on this Mac",
		Detail:   "find the files ng ships in trackers: permission denied",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it running with %+v", result, err, want)
	}
	if !slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("tracker calls = %q, want the tracker still told", w.tracker.Calls)
	}
}

func TestStart_ALaterStartWhoseLoginPassesTellsTheTrackerOnce(t *testing.T) {
	w := newWorld()
	w.docker.Replies = map[string]ng.LoginReply{"acme": {Status: 401}}
	if result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil || !result.Failed() || !result.Running {
		t.Fatalf("first Run() = %+v, %v, want it running with its login refused", result, err)
	}
	w.docker.Replies, w.docker.Calls, w.tracker.Calls = nil, nil, nil

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Equal(result.Actions, []ng.StartAction{ng.SetGitIdentity, ng.CheckLogin, ng.StartTicket}) {
		t.Errorf("second Run() = %+v, %v, want the git identity set, the login checked, then the tracker told", result, err)
	}
	mirror := monorepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mirror, "read " + mirror, "start fake api-42"}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("second run's tracker calls = %q, want %q", w.tracker.Calls, want)
	}
	if want := []string{setIdentity, "check-login ng-api-42 acme", "mark-ticket-started ng-api-42"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("second run's calls = %q, want %q", w.docker.Calls, want)
	}
	w.docker.Calls, w.tracker.Calls = nil, nil

	if _, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil {
		t.Fatalf("third Run: %v", err)
	}

	if len(w.tracker.Calls) != 0 || !slices.Equal(w.docker.Calls, []string{setIdentity, "check-login ng-api-42 acme"}) {
		t.Errorf("third run called %q and %q, want the git identity set again and the login checked", w.tracker.Calls, w.docker.Calls)
	}
}

func TestStart_TrackerFilesThatCannotBeReadOnlyWarnWhenTheStartOnlyTellsTheTracker(t *testing.T) {
	tests := []struct {
		name   string
		breaks func(*agenttest.Tracker)
		detail string
		fix    string
	}{
		{
			name:   "a missing mirror",
			breaks: func(tracker *agenttest.Tracker) { tracker.Origins = nil },
			detail: "ng cannot tell whether api-42 is a ticket, since the tracker files of github.com/northgain/monorepo could not be read: " +
				"github.com/northgain/monorepo has no mirror: /home/dev/.cache/ng/repos/github.com/northgain/monorepo.git: not found",
			fix: "ng setup, then ng start worker api-42",
		},
		{
			name:   "a tracker file on this Mac ng cannot read",
			breaks: func(tracker *agenttest.Tracker) { tracker.FilesErr = errors.New("parse api.toml: bad key") },
			detail: "The tracker files could not be read: read the tracker files: parse api.toml: bad key",
			fix:    "ng start worker api-42 tells it again",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			agent := agenttest.Joined(ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true})
			w.docker.Container, w.docker.Labels, w.docker.Status, w.docker.Runs = ng.ContainerRunning, agent.Labels(), string(ng.HarnessReady), true
			w.docker.HubKnows = agenttest.KnownTo(agent)
			tt.breaks(w.tracker)

			result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

			want := ng.Diagnostic{
				Severity: ng.SeverityWarning,
				Reason:   ng.ReasonCheckFailed,
				Summary:  "No tracker will be told work on api-42 has begun, since ng cannot tell which tracker it is on",
				Detail:   tt.detail,
				Fix:      tt.fix,
			}
			if err != nil || result.Failed() || !slices.Equal(result.Actions, []ng.StartAction{ng.CheckLogin}) || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
				t.Errorf("Run() = %+v, %v,\nwant only the login checked, with %+v", result, err, want)
			}
			if w.docker.TicketStarted {
				t.Error("ticket recorded as started, want it told by a later start")
			}
		})
	}
}

func TestStart_CtrlCOnceTheTrackerIsToldStillRecordsIt(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.tracker.OnCall = func(call string) {
		if call == "start fake api-42" {
			cancel()
		}
	}

	if _, err := w.start().Run(ctx, StartInput{Request: ticketRequest()}); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Run: %v", err)
	}

	if !w.docker.TicketStarted {
		t.Error("ticket not recorded as started, want it recorded, since the tracker was told")
	}
}

func TestStart_ATicketToldButNotRecordedInTimeOnlyWarns(t *testing.T) {
	w := newWorld()
	w.docker.MarkHangs = true
	start := w.start()
	start.MarkLimit = time.Millisecond

	result, err := start.Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !result.Running || len(result.Diagnostics) != 1 || result.Diagnostics[0].Severity != ng.SeverityWarning {
		t.Errorf("Run() = %+v, %v, want it running with one warning", result, err)
	}
}

func TestStart_ATicketToldButNotRecordedOnlyWarns(t *testing.T) {
	w := newWorld()
	w.docker.MarkErr = errors.New("docker exec: container is not running")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "fake was told work on api-42 has begun, but the next start of worker api-42 may tell it again",
		Detail:   "docker exec: container is not running",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it running with %+v", result, err, want)
	}
}

func TestStart_ARefusedLoginLeavesTheTicketUnstarted(t *testing.T) {
	w := newWorld()
	w.docker.Replies = map[string]ng.LoginReply{"acme": {Status: 401}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || !result.Failed() || !result.Running {
		t.Errorf("Run() = %+v, %v, want it running with its login refused", result, err)
	}
	if slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("tracker calls = %q, want the ticket not started", w.tracker.Calls)
	}
}

func TestStart_OnATicketClonesItsRepoFromTheMirrorWithTheGhToken(t *testing.T) {
	w := newWorld()

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	spec := w.docker.Spec
	want := []ng.Repo{monorepo()}
	if !reflect.DeepEqual(spec.Agent.Repos, want) || spec.MirrorsDir != mirrorsDir || spec.GitToken.Reveal() != "gho_fake" {
		t.Errorf("spec cloned %+v from mirrors in %q, want %+v from %q with the gh token", spec.Agent.Repos, spec.MirrorsDir, want, mirrorsDir)
	}
	if !slices.Equal(w.tokens.Calls, []string{"token github.com"}) {
		t.Errorf("token reads = %q, want the token for github.com", w.tokens.Calls)
	}
	clone := slices.Index(w.docker.Calls, "clone-repo ng-api-42 /home/agent/api-42 github.com/northgain/monorepo")
	if boot := slices.Index(w.docker.Calls, "boot ng-api-42"); clone < 0 || slices.Index(w.docker.Calls, setIdentity) != boot+1 || clone != boot+2 {
		t.Errorf("calls = %q, want the git identity set right after boot, then the clone", w.docker.Calls)
	}
}

func TestStart_AReadyAgentOnAHarnessNgNoLongerHasIsOnlyGivenItsGitIdentity(t *testing.T) {
	w := newWorld()
	gone := ng.Agent{Target: "api-42", Kind: "worker", Harness: "gone", Model: "small", OnTicket: true,
		Repos: []ng.Repo{monorepo()}}
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, gone.Labels()
	w.docker.Status, w.docker.Runs, w.docker.TicketStarted = string(ng.HarnessReady), true, true

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Equal(w.docker.Calls, []string{setIdentity}) {
		t.Errorf("Run() = %+v, %v with calls %q, want only the git identity set", result, err, w.docker.Calls)
	}
}

func TestStart_WithNoRepoClonesNothingAndGetsNoToken(t *testing.T) {
	w := newWorld()

	if _, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if spec := w.docker.Spec; len(spec.Agent.Repos) != 0 || spec.MirrorsDir != "" || len(w.tokens.Calls) != 0 {
		t.Errorf("spec = %+v after reading tokens %q, want no clone and no token", spec, w.tokens.Calls)
	}
	if slices.ContainsFunc(w.docker.Calls, func(call string) bool { return strings.HasPrefix(call, "clone-repo") }) {
		t.Errorf("calls = %q, want no clone", w.docker.Calls)
	}
}

func TestStart_NoGhTokenRefusesATicketBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.tokens.Err = errors.New("read the gh token for github.com: no oauth token found")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotAuthenticated,
		Summary:  "gh has no token for github.com, which the agent needs to fetch github.com/northgain/monorepo",
		Detail:   "read the gh token for github.com: no oauth token found",
		Fix:      "gh auth login --hostname github.com",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_OnATicketIsRefusedBeforeAnythingIsMadeWhenTheMacsGitHasNoEmail(t *testing.T) {
	w := newWorld()
	w.tracker.GitIdentity.Email = ""

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || !result.Failed() {
		t.Errorf("Run() = %+v, %v, want it refused", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_WithNoRepoNeverReadsTheMacsGitConfig(t *testing.T) {
	w := newWorld()
	w.tracker.IdentityErr = errors.New("git config: fatal: bad config line 1")

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Errorf("Run() = %+v, %v, want an agent that clones nothing started whatever the Mac's git config holds", result, err)
	}
}

func TestStart_OnATicketCommitsAsConfigTomlsGitIdentityWithoutReadingTheMacs(t *testing.T) {
	w := newWorld()
	w.settings.Held.Git = ng.GitIdentity{Name: "Dev at Home", Email: "dev@home.example"}
	w.tracker.IdentityErr = errors.New("git config: fatal: bad config line 1")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Contains(w.docker.Calls, "set-git-identity ng-api-42 Dev at Home <dev@home.example>") {
		t.Errorf("Run() = %+v, %v, calls %q, want the agent given config.toml's name and email", result, err, w.docker.Calls)
	}
}

func TestStart_GitThatCannotBeSetInTheAgentOnlyWarns(t *testing.T) {
	w := newWorld()
	w.docker.IdentityErr = errors.New("set user.name in ng-api-42: error: could not lock config file")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "worker api-42 may not commit as Dev <dev@example.com>",
		Detail:   "set user.name in ng-api-42: error: could not lock config file",
		Fix:      "ng start worker api-42",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it running with the warning %+v", result, err, want)
	}
}

func TestStart_AFailedCloneOfANewAgentSaysToRemoveIt(t *testing.T) {
	w := newWorld()
	w.docker.CloneErr = errors.New("clone the repo in ng-api-42: fatal: could not read Username\x1b[2J")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  "The code of worker api-42 could not be cloned",
		Detail:   "clone the repo in ng-api-42: fatal: could not read Username[2J",
		Fix:      "ng rm api-42",
	}
	if err != nil || result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
	}
	if slices.ContainsFunc(w.docker.Calls, func(call string) bool { return strings.HasPrefix(call, "start-harness") }) {
		t.Errorf("calls = %q, want the harness not started", w.docker.Calls)
	}
}

func TestStart_AStartFinishesACloneAnEarlierStartLeftUndone(t *testing.T) {
	w := newWorld()
	cloning := ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true,
		Repos: []ng.Repo{monorepo()}}
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, cloning.Labels()

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !slices.Equal(result.Actions, []ng.StartAction{ng.SetGitIdentity, ng.CloneRepo, ng.StartHarness, ng.WaitForReady, ng.CheckLogin, ng.StartTicket}) {
		t.Errorf("Run() = %+v, %v, want the clone finished, the harness started and the tracker told", result, err)
	}
	if !slices.Contains(w.docker.Calls, "clone-repo ng-api-42 /home/agent/api-42 github.com/northgain/monorepo") {
		t.Errorf("calls = %q, want the agent's own repo cloned", w.docker.Calls)
	}
	if len(w.tokens.Calls) != 0 {
		t.Errorf("token reads %q, want none", w.tokens.Calls)
	}
}

func TestStart_ANewAgentTheUserStartsIsToldToBeginOnlyOnATicket(t *testing.T) {
	onTicket := func(kind string) ng.StartRequest {
		asked := ticketRequest()
		asked.Kind = kind
		return asked
	}
	tests := []struct {
		name  string
		asked ng.StartRequest
		want  bool
	}{
		{name: "a worker on a ticket", asked: onTicket(ng.WorkerKind), want: true},
		{name: "an orchestrator on a ticket", asked: onTicket(ng.OrchestratorKind), want: true},
		{name: "a worker on a name", asked: scratchRequest(), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.kinds[ng.OrchestratorKind] = agenttest.Kind{Prompt: "You are an orchestrator.\n"}

			result, err := w.start().Run(t.Context(), StartInput{Request: tt.asked})

			if err != nil || result.Failed() || !result.Created {
				t.Fatalf("Run() = %+v, %v, want it started", result, err)
			}
			if told := toldToBegin(w.docker.Calls); told != tt.want {
				t.Errorf("told to begin = %t, want %t; the calls were %q", told, tt.want, w.docker.Calls)
			}
		})
	}
}

func TestStart_ANewAgentOnATicketIsHandedItsTicketInItsPrompt(t *testing.T) {
	w := newWorld()
	w.kinds = agenttest.Kinds{"worker": {Prompt: "{{if .Ticket}}{{.Ticket.ID}}: {{.Ticket.Title}}{{end}}"}}

	if _, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "api-42: Fix it"}}; !slices.Equal(w.docker.Files, want) {
		t.Errorf("files = %+v, want %+v", w.docker.Files, want)
	}
}

func TestStart_ANewAgentOnATicketKeepsTheTitleItsTrackerGave(t *testing.T) {
	w := newWorld()
	w.tracker.Details.Title = "fix login on safari"

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := "fix login on safari"; result.Agent.TicketTitle != want || w.docker.Labels["ng.title"] != want {
		t.Errorf("agent's title = %q labelled %v, want %q on both", result.Agent.TicketTitle, w.docker.Labels, want)
	}
}

func TestStart_AnAgentOnATicketWhoseHarnessNeverCameUpGetsItsTicketAgainAndTellsTheTracker(t *testing.T) {
	w := newWorld()
	w.kinds = agenttest.Kinds{"worker": {Prompt: "{{.Ticket.Title}}"}}
	w.tracker.Details.Title = "Fix it now"
	cloning := ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true,
		Repos: []ng.Repo{monorepo()}}
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, cloning.Labels()

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "Fix it now"}}; !slices.Equal(w.docker.Files, want) {
		t.Errorf("files = %+v, want %+v", w.docker.Files, want)
	}
	if !toldToBegin(w.docker.Calls) {
		t.Errorf("calls = %q, want the harness told to begin", w.docker.Calls)
	}
	mirror := monorepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mirror, "read " + mirror, "get fake api-42", "read " + mirror + " " + rootKind, "start fake api-42"}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("tracker calls = %q, want %q", w.tracker.Calls, want)
	}
}

func TestStart_ARefusedNewAgentOnATicketLeavesTheTrackerAlone(t *testing.T) {
	w := newWorld()
	request := ticketRequest()
	request.Harness = "missing"

	result, err := w.start().Run(t.Context(), StartInput{Request: request})

	if err != nil || len(result.Diagnostics) != 1 || !result.Failed() || strings.Contains(result.Diagnostics[0].Summary, "could not get") {
		t.Errorf("Run() = %+v, %v, want only the harness refused", result.Diagnostics, err)
	}
	if len(w.tracker.Calls) != 0 {
		t.Errorf("tracker calls = %q, want none", w.tracker.Calls)
	}
}

func TestStart_ARefusedRestartOfAnAgentOnATicketLeavesTheTrackerAlone(t *testing.T) {
	w := newWorld()
	cloning := ng.Agent{Target: "api-42", Kind: "worker", Harness: "fake", Model: "small", OnTicket: true,
		Repos: []ng.Repo{monorepo()}}
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, cloning.Labels()
	request := ticketRequest()
	request.Model = "large"

	result, err := w.start().Run(t.Context(), StartInput{Request: request})

	if err != nil || len(result.Diagnostics) != 1 || !result.Failed() || strings.Contains(result.Diagnostics[0].Summary, "could not get") {
		t.Errorf("Run() = %+v, %v, want only the model refused", result.Diagnostics, err)
	}
	if len(w.tracker.Calls) != 0 {
		t.Errorf("tracker calls = %q, want none", w.tracker.Calls)
	}
}

func apiInApp() ng.TrackerFile {
	return ng.TrackerFile{Tracker: "fake", Repo: monorepo(), Path: "apps/api/.ng/trackers/fake/api.toml", App: "apps/api/", Level: ng.TrackerInApp, Prefix: "api"}
}

func TestStart_ATicketInAnAppGetsTheAppsPromptReadFromTheMirror(t *testing.T) {
	w := newWorld()
	repo := monorepo()
	mirror := repo.Mirror(mirrorsDir)
	w.tracker.OnMac, w.tracker.InRepos = nil, map[string][]ng.TrackerFile{repo.Name: {apiInApp()}}
	w.tracker.RepoFiles = map[string][]ng.RepoFile{mirror: {
		{Path: ".ng/agents/worker/prompt.md", Data: []byte("The root's.\n")},
		{Path: "apps/api/.ng/agents/worker/prompt.md", Data: []byte("The app's, on {{.Ticket.ID}}.\n")},
	}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "The app's, on api-42.\n"}}; !slices.Equal(w.docker.Files, want) {
		t.Errorf("files = %+v, want %+v", w.docker.Files, want)
	}
	if want := (ng.KindFile{Level: ng.KindInApp, Repo: repo, Path: "apps/api/.ng/agents/worker/prompt.md", Text: "The app's, on {{.Ticket.ID}}.\n"}); result.Prompt != want {
		t.Errorf("prompt = %+v, want %+v", result.Prompt, want)
	}
	read := "read " + mirror + " :(literal)apps/api/.ng/agents/worker/agent.toml :(literal)apps/api/.ng/agents/worker/prompt.md :(literal)apps/api/.ng/agents/worker/Dockerfile " + rootKind + rootDockerfile
	if !slices.Contains(w.tracker.Calls, read) {
		t.Errorf("tracker calls = %q, want %q among them", w.tracker.Calls, read)
	}
}

func TestStart_AnAgentOnANameIsHandedTheNearestPromptAndReadsNoRepo(t *testing.T) {
	w := newWorld()
	w.kinds = agenttest.Kinds{"worker": {BuiltInPrompt: "Built in.\n"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "Built in.\n"}}; !slices.Equal(w.docker.Files, want) || result.Prompt.Level != ng.KindBuiltIn {
		t.Errorf("files = %+v from %+v, want %+v from the one built in", w.docker.Files, result.Prompt, want)
	}
	if len(w.tracker.Calls) != 0 {
		t.Errorf("tracker calls = %q, want no repo read", w.tracker.Calls)
	}
}

func TestStart_AKindsFilesTheMirrorCannotGiveIsRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.tracker.RepoFilesErr = errors.New("git cat-file: bad object")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError, Reason: ng.ReasonCheckFailed,
		Summary: "ng could not read the files of the kind worker from github.com/northgain/monorepo",
		Detail:  "git cat-file: bad object",
	}
	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0] != want {
		t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
	}
	if len(w.docker.Calls) != 0 || slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("calls = %q and %q, want nothing made and no tracker told", w.docker.Calls, w.tracker.Calls)
	}
}

func TestStart_ARepoFileOfAKindNgCannotReadIsRefusedByName(t *testing.T) {
	const prompt = ".ng/agents/worker/prompt.md"
	tests := []struct {
		name   string
		unread ng.FilesRead
		want   string
	}{
		{name: "a link", unread: ng.FilesRead{NotFiles: []string{prompt}}, want: ng.NotAFile(prompt).Error()},
		{name: "a file too large", unread: ng.FilesRead{TooLarge: []string{prompt}}, want: ng.FileTooLarge(prompt, ng.MostRepoFile).Error()},
		{
			name:   "both",
			unread: ng.FilesRead{NotFiles: []string{".ng/agents/worker/agent.toml"}, TooLarge: []string{prompt}},
			want:   ng.NotAFile(".ng/agents/worker/agent.toml").Error() + "; " + ng.FileTooLarge(prompt, ng.MostRepoFile).Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.tracker.Unread = map[string]ng.FilesRead{monorepo().Mirror(mirrorsDir): tt.unread}

			result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Detail != tt.want || len(w.docker.Calls) != 0 {
				t.Errorf("Run() = %+v, %v with calls %q, want %q and nothing made", result.Diagnostics, err, w.docker.Calls, tt.want)
			}
		})
	}
}

func TestStart_ALinkInAFolderNamedLikeAKindsFileIsPassedOver(t *testing.T) {
	w := newWorld()
	w.tracker.Unread = map[string]ng.FilesRead{monorepo().Mirror(mirrorsDir): {NotFiles: []string{".ng/agents/worker/Dockerfile/link"}}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Errorf("Run() = %+v, %v, want it started", result, err)
	}
}

func TestStart_ATrackerFileTooLargeRefusesTheTicketAndALinkedOneIsPassedOver(t *testing.T) {
	const file = ".ng/trackers/fake/api.toml"
	mirror := monorepo().Mirror(mirrorsDir)
	w := newWorld()
	w.tracker.Unread = map[string]ng.FilesRead{mirror: {TooLarge: []string{file}}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.FileTooLarge(file, ng.MostRepoTOML).Error()
	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Detail != want || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want %q and nothing made", result.Diagnostics, err, w.docker.Calls, want)
	}

	w.tracker.Unread = map[string]ng.FilesRead{mirror: {NotFiles: []string{file}}}
	if result, err = w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil || result.Failed() {
		t.Errorf("Run() with a link = %+v, %v, want it started", result, err)
	}
}

func reviewerInApp(w *world, settings ...ng.RepoFile) {
	repo := monorepo()
	w.tracker.OnMac, w.tracker.InRepos = nil, map[string][]ng.TrackerFile{repo.Name: {apiInApp()}}
	prompt := ng.RepoFile{Path: "apps/api/.ng/agents/reviewer/prompt.md", Data: []byte("Review {{.Ticket.ID}}.\n")}
	w.tracker.RepoFiles = map[string][]ng.RepoFile{repo.Mirror(mirrorsDir): append(settings, prompt)}
}

func TestStart_AKindOnlyTheTicketsAppDefinesStartsTheAgentAndASecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	reviewerInApp(w)
	request := StartInput{Request: ng.StartRequest{Target: "api-42", Kind: "reviewer"}}

	result, err := w.start().Run(t.Context(), request)

	if err != nil || result.Failed() || result.Agent.Kind != "reviewer" {
		t.Fatalf("Run() = %+v, %v, want a reviewer started", result, err)
	}
	if want := []ng.AgentFile{{Path: ".fake/prompt.md", Content: "Review api-42.\n"}}; !slices.Equal(w.docker.Files, want) {
		t.Errorf("files = %+v, want %+v", w.docker.Files, want)
	}

	w.docker.Calls = nil
	again, err := w.start().Run(t.Context(), request)

	if err != nil || again.Failed() || !slices.Equal(w.docker.Calls, []string{setIdentity, "check-login ng-api-42 acme"}) {
		t.Errorf("second Run() = %+v, %v with calls %q, want the git identity set again and the login checked", again, err, w.docker.Calls)
	}
}

func TestStart_ATicketInAnAppRunsOnTheImageBuiltFromTheAppsFolder(t *testing.T) {
	w := newWorld()
	const folder = "apps/api/.ng/agents/reviewer/"
	reviewerInApp(w,
		ng.RepoFile{Path: folder + ng.Dockerfile, Data: []byte("ARG BASE\nFROM ${BASE}\nCOPY tools/lint /usr/local/bin/\n")},
		ng.RepoFile{Path: folder + "tools/lint", Data: []byte("#!/bin/sh\n")},
		ng.RepoFile{Path: ".ng/agents/reviewer/" + ng.Dockerfile, Data: []byte("FROM debian\n")})
	w.docker.ImageThere, w.docker.NetworkThere = true, true

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "api-42", Kind: "reviewer"}})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	image := ng.Image{Repository: "ng-kind-reviewer", Args: map[string]string{"BASE": agenttest.Base().Tag()}, Files: map[string]ng.ImageFile{
		ng.Dockerfile: {Text: "ARG BASE\nFROM ${BASE}\nCOPY tools/lint /usr/local/bin/\n"},
		ng.PromptName: {Text: "Review {{.Ticket.ID}}.\n"},
		"tools/lint":  {Text: "#!/bin/sh\n"},
	}}
	if w.docker.Calls[0] != "build ng-kind-reviewer" || w.docker.Spec.Image != image.Tag() {
		t.Errorf("made from %s after %q, want %s built first from the app's folder", w.docker.Spec.Image, w.docker.Calls, image.Tag())
	}
}

func TestStart_ARepoDockerfileNgCannotBuildIsRefusedBeforeAnythingIsMade(t *testing.T) {
	const path = "apps/api/.ng/agents/reviewer/Dockerfile"
	const where = "github.com/northgain/monorepo/" + path
	tests := []struct {
		name       string
		dockerfile string
		folderErr  error
		want       ng.Diagnostic
	}{
		{
			name:       "one that does not build on the base",
			dockerfile: "FROM debian\n",
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonUnusable,
				Summary: "ng cannot use " + where,
				Detail:  `line 1 is "FROM debian", and a Dockerfile ng loads must start with ARG BASE, then FROM ${BASE}`,
				Fix:     "correct it on the default branch of github.com/northgain/monorepo",
			},
		},
		{
			name:       "one whose folder cannot be read",
			dockerfile: "ARG BASE\nFROM ${BASE}\n",
			folderErr:  errors.New("hosts is a link"),
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonCheckFailed,
				Summary: "ng could not read the folder of " + where + ", which its image is built from",
				Detail:  "hosts is a link",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			reviewerInApp(w, ng.RepoFile{Path: path, Data: []byte(tt.dockerfile)})
			w.tracker.FolderErr = tt.folderErr

			result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "api-42", Kind: "reviewer"}})

			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0] != tt.want {
				t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, tt.want)
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %q, want nothing made", w.docker.Calls)
			}
		})
	}
}

func TestStart_AKindOnlyARepoDefinesIsUnknownToAnAgentThatClonesNothing(t *testing.T) {
	w := newWorld()
	reviewerInApp(w)

	_, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "reviewer", Repos: ng.RepoChoice{Pick: ng.ReposNone}}})

	var unknown ng.NameError
	if !errors.As(err, &unknown) || len(w.tracker.Calls) != 0 || len(w.docker.Calls) != 0 {
		t.Errorf("err = %v with calls %q and %q, want the kind unknown, and no repo read", err, w.tracker.Calls, w.docker.Calls)
	}
}

func webRepo() ng.Repo {
	return ngtest.Repo("https://github.com/northgain/web")
}

// withWeb lists and mirrors a second repo beside Monorepo.
func withWeb(w *world) {
	w.settings.Held.File.Repos = []ng.Repo{monorepo(), webRepo()}
	w.tracker.Origins[webRepo().Mirror(mirrorsDir)] = webRepo().URL
}

func TestStart_OnANameClonesEveryRepoFromItsFetchedMirrorAndASecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	withWeb(w)
	request := StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}}

	result, err := w.start().Run(t.Context(), request)

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	wantCalls := []string{
		"build ng-base", "remove-older ng-base", "create-network ng-hub-network", "create ng-scratch", "join-hub scratch", "boot ng-scratch",
		"set-git-identity ng-scratch Dev <dev@example.com>",
		"clone-repo ng-scratch /home/agent/scratch/monorepo github.com/northgain/monorepo",
		"clone-repo ng-scratch /home/agent/scratch/web github.com/northgain/web",
		"write-home ng-scratch /home/agent/scratch", "clear-status ng-scratch",
		"start-harness ng-scratch /home/agent/scratch fake --model small", "check-login ng-scratch acme",
	}
	if !slices.Equal(w.docker.Calls, wantCalls) {
		t.Errorf("calls = %q,\nwant %q", w.docker.Calls, wantCalls)
	}
	mono, web := monorepo().Mirror(mirrorsDir), webRepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mono, "fetch " + web, readApps(mono), readApps(web)}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("git calls = %q, want %q", w.tracker.Calls, want)
	}
	if !slices.Equal(w.tokens.Calls, []string{"token github.com"}) || w.docker.Spec.GitToken.Reveal() != "gho_fake" {
		t.Errorf("token reads = %q, want the one token of the repos' server", w.tokens.Calls)
	}

	w.docker.Calls = nil
	again, err := w.start().Run(t.Context(), request)

	if err != nil || again.Failed() || !slices.Equal(w.docker.Calls, []string{"set-git-identity ng-scratch Dev <dev@example.com>", "check-login ng-scratch acme"}) {
		t.Errorf("second Run() = %+v, %v with calls %q, want the git identity set again and the login checked", again, err, w.docker.Calls)
	}
}

func TestStart_OnANameWithAMainRepoStartsInItOnItsKindsImageAndASecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	withWeb(w)
	const dockerfile = "ARG BASE\nFROM ${BASE}\nRUN apt-get install -y node\n"
	w.tracker.RepoFiles = map[string][]ng.RepoFile{webRepo().Mirror(mirrorsDir): {
		{Path: ".ng/agents/worker/" + ng.Dockerfile, Data: []byte(dockerfile)},
		{Path: ".ng/agents/worker/" + ng.PromptName, Data: []byte("Build the web.\n")},
	}}
	w.docker.ImageThere, w.docker.NetworkThere = true, true
	request := StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker", Main: "web"}}

	result, err := w.start().Run(t.Context(), request)

	if err != nil || result.Failed() || result.Prompt.Where() != "github.com/northgain/web/.ng/agents/worker/prompt.md" {
		t.Fatalf("Run() = %+v, %v, want it started on the main repo's prompt", result, err)
	}
	image := ng.Image{Repository: "ng-kind-worker", Args: map[string]string{"BASE": agenttest.Base().Tag()}, Files: map[string]ng.ImageFile{
		ng.Dockerfile: {Text: dockerfile}, ng.PromptName: {Text: "Build the web.\n"},
	}}
	wantCalls := []string{
		"build ng-kind-worker", "remove-older ng-kind-worker", "create ng-scratch", "join-hub scratch", "boot ng-scratch",
		"set-git-identity ng-scratch Dev <dev@example.com>",
		"clone-repo ng-scratch /home/agent/scratch/web github.com/northgain/web",
		"clone-repo ng-scratch /home/agent/scratch/monorepo github.com/northgain/monorepo",
		"write-home ng-scratch /home/agent/scratch/web", "clear-status ng-scratch",
		"start-harness ng-scratch /home/agent/scratch/web fake --model small", "check-login ng-scratch acme",
	}
	if !slices.Equal(w.docker.Calls, wantCalls) || w.docker.Spec.Image != image.Tag() {
		t.Errorf("calls = %q on %s,\nwant %q on %s", w.docker.Calls, w.docker.Spec.Image, wantCalls, image.Tag())
	}

	w.docker.Calls = nil
	again, err := w.start().Run(t.Context(), request)

	if err != nil || again.Failed() || !slices.Equal(w.docker.Calls, []string{"set-git-identity ng-scratch Dev <dev@example.com>", "check-login ng-scratch acme"}) {
		t.Errorf("second Run() = %+v, %v with calls %q, want the git identity set again and the login checked", again, err, w.docker.Calls)
	}
}

func TestStart_OnANameWithOneRepoTakesItsKindFromThatRepo(t *testing.T) {
	w := newWorld()
	repo := monorepo()
	w.tracker.RepoFiles = map[string][]ng.RepoFile{repo.Mirror(mirrorsDir): {{Path: ".ng/agents/reviewer/prompt.md", Data: []byte("Review.\n")}}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "reviewer"}})

	if err != nil || result.Failed() || result.Prompt.Where() != "github.com/northgain/monorepo/.ng/agents/reviewer/prompt.md" {
		t.Errorf("Run() = %+v, %v, want it started on the repo's prompt", result, err)
	}
}

func TestStart_OnANameReportsEveryMirrorItCannotCloneFromBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	withWeb(w)
	w.tracker.Origins = nil

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}})

	var got []string
	for _, problem := range result.Diagnostics {
		got = append(got, problem.Summary+": "+problem.Fix)
	}
	want := []string{"github.com/northgain/monorepo has no mirror: ng setup", "github.com/northgain/web has no mirror: ng setup"}
	if err != nil || !slices.Equal(got, want) || len(w.docker.Calls) != 0 {
		t.Errorf("Run() reported %q, %v with calls %q, want %q and nothing made", got, err, w.docker.Calls, want)
	}
}

func TestStart_OnANameClonesFromAMirrorItCannotFetchWithAWarning(t *testing.T) {
	w := newWorld()
	w.tracker.FetchErr = errors.New("fatal: could not resolve host")

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning, Reason: ng.ReasonCheckFailed,
		Summary: "github.com/northgain/monorepo could not be fetched, so its files are read as last fetched",
		Detail:  "fatal: could not resolve host",
	}
	if err != nil || result.Failed() || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it started with %+v", result, err, want)
	}
}

func TestStart_ACloneThatFailsAmongSeveralNamesItsRepo(t *testing.T) {
	w := newWorld()
	withWeb(w)
	w.docker.CloneErr = errors.New("fatal: could not read Username")

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Summary != "github.com/northgain/monorepo could not be cloned for worker scratch" {
		t.Errorf("Run() = %+v, %v, want the repo that failed named", result.Diagnostics, err)
	}
}

func TestStart_AnAgentFileNgCannotUseIsRefusedBeforeAnythingIsMade(t *testing.T) {
	const inApp, onMac = "apps/api/.ng/agents/reviewer/agent.toml", "/home/dev/.config/ng/agents/reviewer/agent.toml"
	tests := []struct {
		name      string
		inApp     []ng.RepoFile
		onMac     string
		wantWhere string
		wantFix   string
	}{
		{
			name: "one in the repo is named by its place there", inApp: []ng.RepoFile{{Path: inApp, Data: []byte(agenttest.BadSettings)}},
			wantWhere: "github.com/northgain/monorepo/" + inApp, wantFix: "correct it on the default branch of github.com/northgain/monorepo",
		},
		{name: "one on this Mac is named by its path", onMac: agenttest.BadSettings, wantWhere: onMac, wantFix: "edit " + onMac},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			reviewerInApp(w, tt.inApp...)
			w.kinds["reviewer"] = agenttest.Kind{Settings: tt.onMac}

			result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "api-42", Kind: "reviewer"}})

			want := ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonUnusable,
				Summary: "ng cannot use " + tt.wantWhere, Detail: tt.wantWhere + ": ng does not know the key nope", Fix: tt.wantFix,
			}
			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0] != want {
				t.Errorf("Run() = %+v, %v, want %+v", result.Diagnostics, err, want)
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %q, want nothing made", w.docker.Calls)
			}
		})
	}
}

func TestStart_AKindWithNoPromptAnywhereIsRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.kinds = agenttest.Kinds{"worker": {}}

	result, err := w.start().Run(t.Context(), StartInput{Request: scratchRequest()})

	got := result.Diagnostics
	if err != nil || len(got) != 1 || got[0].Summary != "ng has no prompt for the kind worker" || got[0].Fix != "write /home/dev/.config/ng/agents/worker/prompt.md" {
		t.Errorf("Run() = %+v, %v, want the kind refused for its prompt", result.Diagnostics, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_APromptItCannotFillIsRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.kinds = agenttest.Kinds{"worker": {Prompt: "{{.Ticket.Owner}}"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonUnusable || !result.Failed() {
		t.Errorf("Run() = %+v, %v, want one Unusable error", result.Diagnostics, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want nothing made", w.docker.Calls)
	}
}

func TestStart_ACloneThatHangsIsGivenUpOn(t *testing.T) {
	w := newWorld()
	w.docker.CloneHangs = true
	start := w.start()
	start.CloneLimit = time.Millisecond

	result, err := start.Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Detail != "it was given up on after 0 s" {
		t.Errorf("Run() = %+v, %v, want the clone given up on", result, err)
	}
}

func TestStart_AMissingMirrorRefusesATicketEvenWhenTheMacDefinesItsPrefix(t *testing.T) {
	w := newWorld()
	w.tracker.Origins = nil

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "ng cannot tell whether api-42 is a ticket, since the tracker files of github.com/northgain/monorepo could not be read",
		Detail:   "github.com/northgain/monorepo has no mirror: /home/dev/.cache/ng/repos/github.com/northgain/monorepo.git: not found",
		Fix:      "ng setup",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
	}
	if len(w.tracker.Calls) != 0 || len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q and %q, want none", w.tracker.Calls, w.docker.Calls)
	}
}

func TestStart_AMirrorIsFetchedOnlyWhileItsLockIsHeld(t *testing.T) {
	w := newWorld()

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := []string{monorepo().Name}; !slices.Equal(w.tracker.FetchedHeld, want) || w.tracker.Held != "" {
		t.Errorf("fetched holding %q and still holding %q, want one fetch holding %q and the lock released", w.tracker.FetchedHeld, w.tracker.Held, want)
	}
}

func TestStart_AMirrorWhoseLockCannotBeTakenIsReadAsLastFetchedWithAWarning(t *testing.T) {
	w := newWorld()
	w.tracker.LockErr = errors.New("lock the mirror of github.com/northgain/monorepo: permission denied")
	mirror := monorepo().Mirror(mirrorsDir)

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "github.com/northgain/monorepo could not be fetched, so its tracker files are read as last fetched",
		Detail:   "lock the mirror of github.com/northgain/monorepo: permission denied",
	}
	if err != nil || result.Failed() || !result.Running || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run() = %+v, %v, want it started with %+v", result, err, want)
	}
	if slices.Contains(w.tracker.Calls, "fetch "+mirror) {
		t.Errorf("tracker calls = %q, want no fetch without the lock", w.tracker.Calls)
	}
}

func TestStart_OnANameClonesOnlyTheRepoDefaultReposNamesAndStartsInIt(t *testing.T) {
	w := newWorld()
	withWeb(w)
	w.settings.Held.File.DefaultRepos = ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"web"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}})

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v, want it started", result, err)
	}
	if want := []ng.Repo{webRepo()}; !reflect.DeepEqual(w.docker.Spec.Agent.Repos, want) {
		t.Errorf("repos = %+v, want %+v", w.docker.Spec.Agent.Repos, want)
	}
	if !slices.Contains(w.docker.Calls, "start-harness ng-scratch /home/agent/scratch fake --model small") {
		t.Errorf("calls = %q, want the harness started in web's clone", w.docker.Calls)
	}
}

// pickingRequest asks for an agent on api-42 with no kind, so the start picks one from the ticket's children.
func pickingRequest() ng.StartRequest {
	return ng.StartRequest{Target: "api-42"}
}

func TestStart_ATicketWithOpenChildrenAndNoKindStartsAnOrchestratorAndSaysWhyFirst(t *testing.T) {
	w := newWorld()
	w.kinds[ng.OrchestratorKind] = agenttest.Kind{Prompt: "You run workers.\n"}
	w.tracker.Tree = []ng.TicketChild{{Ticket: "api-43", Title: "Part", Open: true, Parent: "api-42", Blockers: []string{}}}
	progress := &recorder{}

	result, err := w.start().Run(t.Context(), StartInput{Request: pickingRequest(), Progress: progress})

	if err != nil || result.Failed() || result.Agent.Kind != ng.OrchestratorKind {
		t.Fatalf("Run() = %+v, %v, want an orchestrator started", result, err)
	}
	want := &ng.KindPick{Ticket: ng.Ticket{Prefix: "api", Number: 42}, Kind: ng.OrchestratorKind, Open: 1}
	if !reflect.DeepEqual(result.Picked, want) {
		t.Errorf("picked %+v, want %+v", result.Picked, want)
	}
	if len(progress.events) < 2 || progress.events[0] != "picked orchestrator" || progress.events[1] != "planned api-42" {
		t.Errorf("progress = %q, want the pick told before the plan", progress.events)
	}
	if i := slices.Index(w.tracker.Calls, "children fake api-42"); i < 0 || i < slices.Index(w.tracker.Calls, "get fake api-42") {
		t.Errorf("tracker calls = %q, want the children read once the ticket was got", w.tracker.Calls)
	}
	if w.docker.Labels["ng.kind"] != ng.OrchestratorKind {
		t.Errorf("labels = %v, want the orchestrator kind", w.docker.Labels)
	}
}

func TestStart_SecondRunWithNoKindStartsTheAgentTheTicketHasAndReadsNothing(t *testing.T) {
	w := newWorld()
	w.kinds[ng.OrchestratorKind] = agenttest.Kind{Prompt: "You run workers.\n"}
	w.tracker.Tree = []ng.TicketChild{{Ticket: "api-43", Title: "Part", Open: true, Parent: "api-42", Blockers: []string{}}}
	if _, err := w.start().Run(t.Context(), StartInput{Request: pickingRequest()}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	w.docker.Calls, w.tracker.Calls = nil, nil
	w.tracker.Tree = nil

	result, err := w.start().Run(t.Context(), StartInput{Request: pickingRequest()})

	if err != nil || result.Failed() || result.Agent.Kind != ng.OrchestratorKind || result.Picked != nil {
		t.Errorf("second Run() = %+v, %v, want the orchestrator kept with nothing picked", result, err)
	}
	if len(w.tracker.Calls) != 0 || !slices.Equal(w.docker.Calls, []string{setIdentity, "check-login ng-api-42 acme"}) {
		t.Errorf("second run called %q and %q, want nothing looked up", w.tracker.Calls, w.docker.Calls)
	}
}

func TestStart_ChildrenThatCannotBeReadStartNothing(t *testing.T) {
	w := newWorld()
	w.tracker.Seeds = agenttest.OutdatedSeed()
	w.tracker.ChildrenErr = errors.New("fake children api-42: usage: ng-tracker get|start <ticket>")

	result, err := w.start().Run(t.Context(), StartInput{Request: pickingRequest()})

	outdated := *ng.TrackerOutdated(&ng.TrackerSeed{Name: "fake", Dir: "/home/dev/.config/ng/trackers/fake", Files: agenttest.OutdatedSeed()})
	unread := ng.ChildrenUnread(ng.TicketOn{Ticket: ng.Ticket{Prefix: "api", Number: 42}, Tracker: agenttest.APIFile()}, &ng.TrackerSeed{Files: agenttest.OutdatedSeed()})
	unread.Detail = "fake children api-42: usage: ng-tracker get|start <ticket>"
	if err != nil || result.Created || !slices.Equal(result.Diagnostics, []ng.Diagnostic{outdated, unread}) {
		t.Errorf("Run() = %+v, %v, want %+v and nothing created", result, err, []ng.Diagnostic{outdated, unread})
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %q, want none", w.docker.Calls)
	}
}
