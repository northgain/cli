package ng

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestIsAgentTarget(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   bool
	}{
		{name: "an issue number", target: "42", want: true},
		{name: "the longest issue number", target: strings.Repeat("9", 9), want: true},
		{name: "an issue number one digit too long", target: strings.Repeat("9", 10)},
		{name: "an issue number that starts with zero", target: "042"},
		{name: "zero", target: "0"},
		{name: "a name", target: "scratch", want: true},
		{name: "one letter", target: "a", want: true},
		{name: "a name with digits and dashes", target: "fix-42-b", want: true},
		{name: "the longest name", target: "a" + strings.Repeat("b", 30), want: true},
		{name: "a name one letter too long", target: "a" + strings.Repeat("b", 31)},
		{name: "nothing"},
		{name: "a name that starts with a digit", target: "4scratch"},
		{name: "a name that starts with a dash", target: "-scratch"},
		{name: "an upper case letter", target: "Scratch"},
		{name: "an underscore", target: "my_agent"},
		{name: "a path", target: "a/b"},
		{name: "a line end", target: "scratch\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsAgentTarget(tt.target); got != tt.want {
				t.Errorf("IsAgentTarget(%q) = %v, want %v", tt.target, got, tt.want)
			}
		})
	}
}

func TestIsAgentKind(t *testing.T) {
	tests := []struct {
		name string
		kind string
		want bool
	}{
		{name: "a kind", kind: "worker", want: true},
		{name: "the longest kind", kind: "a" + strings.Repeat("b", 30), want: true},
		{name: "a kind one letter too long", kind: "a" + strings.Repeat("b", 31)},
		{name: "a number", kind: "42"},
		{name: "a kind that starts with a dash", kind: "-worker"},
		{name: "a path out of the agents folder", kind: "../worker"},
		{name: "nothing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsAgentKind(tt.kind); got != tt.want {
				t.Errorf("IsAgentKind(%q) = %v, want %v", tt.kind, got, tt.want)
			}
		})
	}
}

func TestAgentContainer_IsNamedForTheTarget(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{name: "an issue", target: "42", want: "ng-42"},
		{name: "a name", target: "scratch", want: "ng-scratch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := Agent{Target: tt.target, Kind: "worker"}

			if got := agent.Container(); got != tt.want {
				t.Errorf("Container() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAgentLabels_CarryTheWholeAgent(t *testing.T) {
	agent := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	want := map[string]string{
		"ng":         "1",
		"ng.agent":   "scratch",
		"ng.kind":    "worker",
		"ng.harness": "alpha",
		"ng.model":   "sonnet",
	}

	got := agent.Labels()

	if !maps.Equal(got, want) {
		t.Errorf("Labels() = %v, want %v", got, want)
	}
}

func TestAgentFromLabels(t *testing.T) {
	whole := Agent{Target: "42", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	with := func(key, value string) map[string]string {
		labels := whole.Labels()
		labels[key] = value
		return labels
	}
	without := func(key string) map[string]string {
		labels := whole.Labels()
		delete(labels, key)
		return labels
	}
	noModel := whole
	noModel.Model = ""
	tests := []struct {
		name   string
		labels map[string]string
		want   Agent
		found  bool
	}{
		{name: "an agent's own labels", labels: whole.Labels(), want: whole, found: true},
		{name: "labels beside ng's own", labels: with("com.docker.compose.project", "x"), want: whole, found: true},
		{name: "no model", labels: with("ng.model", ""), want: noModel, found: true},
		{name: "a container ng did not make", labels: map[string]string{"ng.agent": "42"}},
		{name: "no labels"},
		{name: "another value for ng", labels: with("ng", "true")},
		{name: "no agent", labels: without("ng.agent")},
		{name: "an agent that is no target", labels: with("ng.agent", "--rm")},
		{name: "a kind that is no kind", labels: with("ng.kind", "../worker")},
		{name: "a harness that is no harness ID", labels: with("ng.harness", "Not An ID")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := AgentFromLabels(tt.labels)

			if got != tt.want || found != tt.found {
				t.Errorf("AgentFromLabels(%v) = %+v, %v, want %+v, %v", tt.labels, got, found, tt.want, tt.found)
			}
		})
	}
}

func TestPickHarness(t *testing.T) {
	tests := []struct {
		name      string
		asked     string
		preferred string
		added     []string
		want      string
		refused   Diagnostic
	}{
		{
			name:      "the one asked for wins over the default",
			asked:     "beta",
			preferred: "alpha",
			added:     []string{"alpha", "beta"},
			want:      "beta",
		},
		{
			name:      "the default wins over the only added harness",
			preferred: "alpha",
			added:     []string{"alpha", "beta"},
			want:      "alpha",
		},
		{
			name:  "the only added harness",
			added: []string{"beta"},
			want:  "beta",
		},
		{
			name:  "one asked for that is not added",
			asked: "beta",
			added: []string{"alpha"},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "beta is not an added harness",
				Detail:   "added: alpha",
				Fix:      "ng harness add beta",
			},
		},
		{
			name:      "a default that is not added",
			preferred: "beta",
			added:     []string{"alpha"},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "default_harness is beta, which is not an added harness",
				Detail:   "added: alpha",
				Fix:      "ng harness add beta",
			},
		},
		{
			name: "no harness added",
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "No harness is added",
				Detail:   "added: none",
				Fix:      "ng harness add <harness>",
			},
		},
		{
			name:  "several added and no default",
			added: []string{"alpha", "beta"},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "Several harnesses are added and none is the default",
				Detail:   "added: alpha, beta",
				Fix:      "pass --harness <harness>, or set default_harness in config.toml",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PickHarness(tt.asked, tt.preferred, tt.added)

			if got != tt.want {
				t.Errorf("PickHarness() = %q, want %q", got, tt.want)
			}
			if tt.refused == (Diagnostic{}) {
				if refused != nil {
					t.Errorf("PickHarness() refused with %+v, want no refusal", *refused)
				}
				return
			}
			if refused == nil || *refused != tt.refused {
				t.Errorf("PickHarness() refused with %+v, want %+v", refused, tt.refused)
			}
		})
	}
}

func TestPlanStart_RunningAgentPlansNothing(t *testing.T) {
	wanted := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	tests := []struct {
		name  string
		image bool
	}{
		{name: "with the base image", image: true},
		{name: "with the base image gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := StartSnapshot{BaseImage: tt.image, Container: ContainerRunning, Existing: wanted}

			plan := PlanStart(wanted, found)

			if len(plan.Actions) != 0 || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want nothing planned and nothing refused", plan)
			}
		})
	}
}

func TestPlanStart_Actions(t *testing.T) {
	wanted := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	tests := []struct {
		name  string
		found StartSnapshot
		want  []StartAction
	}{
		{
			name:  "nothing exists",
			found: StartSnapshot{},
			want:  []StartAction{BuildBaseImage, CreateContainer, StartContainer, StartHarness, WaitForReady},
		},
		{
			name:  "the base image exists",
			found: StartSnapshot{BaseImage: true},
			want:  []StartAction{CreateContainer, StartContainer, StartHarness, WaitForReady},
		},
		{
			name:  "a created container that never started",
			found: StartSnapshot{BaseImage: true, Container: ContainerStopped, Existing: wanted},
			want:  []StartAction{StartContainer, StartHarness, WaitForReady},
		},
		{
			name:  "a stopped container whose base image is gone",
			found: StartSnapshot{Container: ContainerStopped, Existing: wanted},
			want:  []StartAction{StartContainer, StartHarness, WaitForReady},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(wanted, tt.found)

			if !slices.Equal(plan.Actions, tt.want) || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want actions %v and nothing refused", plan, tt.want)
			}
		})
	}
}

func TestPlanStart_RefusesAnAgentThatDiffers(t *testing.T) {
	wanted := Agent{Target: "42", Kind: "griller", Harness: "alpha", Model: "sonnet"}
	differs := func(change func(*Agent)) Agent {
		existing := wanted
		change(&existing)
		return existing
	}
	tests := []struct {
		name     string
		state    ContainerState
		existing Agent
		want     Diagnostic
	}{
		{
			name:     "another kind, running",
			state:    ContainerRunning,
			existing: differs(func(a *Agent) { a.Kind = "worker" }),
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "worker 42 already exists",
				Detail:   "one agent per issue or name, whatever its kind",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "another kind, stopped",
			state:    ContainerStopped,
			existing: differs(func(a *Agent) { a.Kind = "worker" }),
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "worker 42 already exists",
				Detail:   "one agent per issue or name, whatever its kind",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "another harness",
			state:    ContainerRunning,
			existing: differs(func(a *Agent) { a.Harness = "beta" }),
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "griller 42 already exists with another harness or model",
				Detail:   "it has beta with model sonnet, not alpha with model sonnet",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "another model",
			state:    ContainerRunning,
			existing: differs(func(a *Agent) { a.Model = "" }),
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "griller 42 already exists with another harness or model",
				Detail:   "it has alpha with its default model, not alpha with model sonnet",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "another model, stopped",
			state:    ContainerStopped,
			existing: differs(func(a *Agent) { a.Model = "opus" }),
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "griller 42 already exists with another harness or model",
				Detail:   "it has alpha with model opus, not alpha with model sonnet",
				Fix:      "ng rm 42",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := StartSnapshot{BaseImage: true, Container: tt.state, Existing: tt.existing}

			plan := PlanStart(wanted, found)

			if len(plan.Actions) != 0 {
				t.Errorf("PlanStart() planned %v, want nothing", plan.Actions)
			}
			if plan.Refused == nil || *plan.Refused != tt.want {
				t.Errorf("PlanStart() refused with %+v, want %+v", plan.Refused, tt.want)
			}
		})
	}
}
