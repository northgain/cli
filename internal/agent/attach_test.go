package agent

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func scratchWorker() ng.Agent {
	return ng.Agent{Target: "scratch", Kind: "worker", Harness: "fake", Model: "small"}
}

func (w *world) attach() Attach {
	return Attach{Kinds: w.kinds, Containers: w.docker, Status: w.docker, Terminal: w.docker}
}

func TestAttach_RefusesAnAgentItCannotAttachTo(t *testing.T) {
	labelled := scratchWorker().Labels()
	tests := []struct {
		name   string
		target string
		kinds  agenttest.Kinds
		docker agenttest.Docker
		want   ng.Diagnostic
	}{
		{
			name:   "a missing agent lists the kinds on this Mac",
			target: "scratch",
			kinds:  agenttest.Kinds{"worker": "", "griller": ""},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonNotFound,
				Summary:  "No agent is named scratch",
				Detail:   "the kinds on this Mac are griller, worker",
				Fix:      "ng start <kind> scratch",
			},
		},
		{
			name:   "a missing agent with one kind on this Mac names it in the fix",
			target: "scratch",
			kinds:  agenttest.Kinds{"worker": ""},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonNotFound,
				Summary:  "No agent is named scratch",
				Detail:   "the kinds on this Mac are worker",
				Fix:      "ng start worker scratch",
			},
		},
		{
			name:   "a missing agent with no kind on this Mac says to run setup",
			target: "scratch",
			kinds:  agenttest.Kinds{},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonNotFound,
				Summary:  "No agent is named scratch",
				Detail:   "there is no kind of agent on this Mac",
				Fix:      "ng setup",
			},
		},
		{
			name:   "a stopped agent is started with its own kind, even one no longer on this Mac",
			target: "scratch",
			kinds:  agenttest.Kinds{"griller": ""},
			docker: agenttest.Docker{Container: ng.ContainerStopped, Labels: labelled, Status: "ready"},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonNotRunning,
				Summary:  "worker scratch is stopped",
				Detail:   "its container does not run",
				Fix:      "ng start worker scratch",
			},
		},
		{
			name:   "a paused agent says where its container stands, which ng start cannot fix",
			target: "scratch",
			docker: agenttest.Docker{Container: ng.ContainerState("paused"), Labels: labelled, Status: "ready", Runs: true},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonUnusable,
				Summary:  "worker scratch cannot be attached to from where its container stands",
				Detail:   "its container is paused",
			},
		},
		{
			name:   "a running container with no harness session says so in ng's words",
			target: "scratch",
			docker: agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonNotRunning,
				Summary:  "fake does not run in worker scratch",
				Detail:   "its tmux session is gone: the harness quit, or has not started yet",
				Fix:      "ng start worker scratch",
			},
		},
		{
			name:   "a container whose labels are not an agent's is left alone",
			target: "scratch",
			docker: agenttest.Docker{Container: ng.ContainerRunning, Labels: ng.AgentSelector("scratch"), Runs: true},
			want: ng.Diagnostic{
				Severity: ng.SeverityError,
				Reason:   ng.ReasonUnusable,
				Summary:  "ng-scratch is labelled as agent scratch, and its other labels are not an agent's",
				Detail:   "ng cannot tell its kind or harness",
				Fix:      "docker container rm --force ng-scratch",
			},
		},
		{
			name:   "a name ng cannot use is refused",
			target: "-scratch",
			docker: agenttest.Docker{Container: ng.ContainerRunning, Labels: labelled, Runs: true},
			want:   *ng.CheckTarget("-scratch"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker = &tt.docker
			if tt.kinds != nil {
				w.kinds = tt.kinds
			}

			result, err := w.attach().Run(t.Context(), AttachInput{Target: tt.target})

			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(result.Diagnostics, []ng.Diagnostic{tt.want}) {
				t.Errorf("diagnostics = %+v, want %+v", result.Diagnostics, tt.want)
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %v, want no attach", w.docker.Calls)
			}
		})
	}
}

func TestAttach_PutsTheTerminalOnARunningHarness(t *testing.T) {
	w := newWorld()
	w.docker = &agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true}

	result, err := w.attach().Run(t.Context(), AttachInput{Target: "scratch"})

	if err != nil || len(result.Diagnostics) != 0 {
		t.Fatalf("Run = %+v, %v; want an attach with no diagnostic", result, err)
	}
	if result.Agent != scratchWorker() {
		t.Errorf("agent = %+v, want %+v", result.Agent, scratchWorker())
	}
	if want := []string{"attach ng-scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
}

func TestAttach_SecondRunChangesNothing(t *testing.T) {
	w := newWorld()
	w.docker = &agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true}
	attach := w.attach()

	for range 2 {
		if _, err := attach.Run(t.Context(), AttachInput{Target: "scratch"}); err != nil {
			t.Fatal(err)
		}
	}

	if want := []string{"attach ng-scratch", "attach ng-scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want only the two attaches", w.docker.Calls)
	}
}

func TestAttach_HarnessThatQuitsWhileAttachedIsAWarning(t *testing.T) {
	w := newWorld()
	w.docker = &agenttest.Docker{
		Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true,
		AttachErr: errors.New("docker exited with status 137"), QuitsWhileAttached: true,
	}

	result, err := w.attach().Run(t.Context(), AttachInput{Target: "scratch"})

	want := ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotRunning,
		Summary:  "fake quit, so worker scratch stopped",
		Detail:   "its tmux session ended while the terminal was on it",
		Fix:      "ng start worker scratch",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) {
		t.Errorf("Run = %+v, %v; want %+v and no error", result.Diagnostics, err, want)
	}
}

func TestAttach_FailedAttachToAHarnessThatStillRunsIsAnError(t *testing.T) {
	w := newWorld()
	failed := errors.New("docker exited with status 1")
	w.docker = &agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true, AttachErr: failed}

	result, err := w.attach().Run(t.Context(), AttachInput{Target: "scratch"})

	if !errors.Is(err, failed) || len(result.Diagnostics) != 0 {
		t.Errorf("Run = %+v, %v; want the attach's error", result.Diagnostics, err)
	}
}

func TestAttach_HarnessThatCannotBeCheckedAfterTheAttachIsAnError(t *testing.T) {
	w := newWorld()
	lost := errors.New("docker exited with status 125")
	w.docker = &agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true}
	w.docker.OnCall = func(string) { w.docker.RunsErr = lost }

	result, err := w.attach().Run(t.Context(), AttachInput{Target: "scratch"})

	if !errors.Is(err, lost) || len(result.Diagnostics) != 0 {
		t.Errorf("Run = %+v, %v; want the failed check's error", result.Diagnostics, err)
	}
}

func TestAttach_ContainerStoppingAsTheHarnessQuitsIsAWarning(t *testing.T) {
	w := newWorld()
	w.docker = &agenttest.Docker{Container: ng.ContainerRunning, Labels: scratchWorker().Labels(), Status: "ready", Runs: true}
	w.docker.OnCall = func(string) {
		w.docker.Container, w.docker.RunsErr = ng.ContainerStopped, errors.New("docker exited with status 126")
	}

	result, err := w.attach().Run(t.Context(), AttachInput{Target: "scratch"})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Severity != ng.SeverityWarning {
		t.Errorf("Run = %+v, %v; want the warning that the harness quit", result.Diagnostics, err)
	}
}
