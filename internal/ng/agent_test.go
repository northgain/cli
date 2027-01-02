package ng

import (
	"maps"
	"reflect"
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
		{name: "the base image's name", target: "base"},
		{name: "the hub's name", target: "hub"},
		{name: "the database's name", target: "postgres"},
		{name: "the proxy's name", target: "proxy"},
		{name: "the cache's name", target: "redis"},
		{name: "a name that only starts like a reserved one", target: "hub-notes", want: true},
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
	tests := []struct {
		name   string
		agent  Agent
		ticket string
		repo   string
		title  string
		main   string
	}{
		{name: "an agent on a name", agent: Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}},
		{
			name: "an agent on a ticket, with the repo it clones as ng lists it",
			agent: Agent{
				Target: "api-42", Kind: "worker", Harness: "alpha", Model: "sonnet", OnTicket: true,
				Repos: []Repo{{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"}},
			},
			ticket: "1",
			repo:   "git@github.com:northgain/api.git",
		},
		{
			name:   "an agent on a ticket, with its ticket's title",
			agent:  Agent{Target: "ng-105", Kind: "worker", Harness: "alpha", Model: "sonnet", OnTicket: true, TicketTitle: "read a service's files"},
			ticket: "1",
			title:  "read a service's files",
		},
		{
			name: "an agent on a name with a main repo of several, which is first",
			agent: Agent{
				Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet",
				Repos: []Repo{repoNamed("github.com/northgain/web"), repoNamed("github.com/northgain/cli")}, MainPicked: true,
			},
			repo: "https://github.com/northgain/web https://github.com/northgain/cli",
			main: "https://github.com/northgain/web",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := map[string]string{
				"ng":         "1",
				"ng.agent":   tt.agent.Target,
				"ng.kind":    "worker",
				"ng.harness": "alpha",
				"ng.model":   "sonnet",
				"ng.ticket":  tt.ticket,
				"ng.repo":    tt.repo,
				"ng.main":    tt.main,
			}
			if tt.title != "" {
				want["ng.title"] = tt.title
			}

			got := tt.agent.Labels()

			if !maps.Equal(got, want) {
				t.Errorf("Labels() = %v, want %v", got, want)
			}
		})
	}
}

func TestAgentTicket_IsReadFromItsTarget(t *testing.T) {
	onTicket := Agent{Target: "api-42", OnTicket: true}

	got, ok := onTicket.Ticket()
	_, asName := Agent{Target: "api-42"}.Ticket()

	if want := (Ticket{Prefix: "api", Number: 42}); got != want || !ok || asName {
		t.Errorf("Ticket() = %+v, %t, and %t for a name, want %+v on a ticket only", got, ok, asName, want)
	}
}

func TestAgentFromLabels(t *testing.T) {
	whole := Agent{Target: "42", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	labelled := func(agent Agent, key, value string) map[string]string {
		labels := agent.Labels()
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
	onTicket := Agent{Target: "api-42", Kind: "worker", Harness: "alpha", Model: "sonnet", OnTicket: true}
	asName := onTicket
	asName.OnTicket = false
	cloning := onTicket
	cloning.Repos = []Repo{{URL: "https://github.com/northgain/api", Name: "github.com/northgain/api", Site: "https://github.com"}}
	clonesAsName := cloning
	clonesAsName.OnTicket = false
	several := clonesAsName
	several.Repos = append(slices.Clone(cloning.Repos), Repo{URL: "git@github.com:northgain/web.git", Name: "github.com/northgain/web", Site: "https://github.com"})
	titled := onTicket
	titled.TicketTitle = "read a service's files"
	madeSafe := onTicket
	madeSafe.TicketTitle = "read[2J a service's files"
	stashing := whole
	stashing.StashKey = KeyStash
	withMain := several
	withMain.MainPicked = true
	tests := []struct {
		name   string
		labels map[string]string
		want   Agent
		found  bool
	}{
		{name: "an agent's own labels", labels: whole.Labels(), want: whole, found: true},
		{name: "labels beside ng's own", labels: labelled(whole, "com.docker.compose.project", "x"), want: whole, found: true},
		{name: "no model", labels: labelled(whole, "ng.model", ""), want: noModel, found: true},
		{name: "a container ng did not make", labels: map[string]string{"ng.agent": "42"}},
		{name: "no labels"},
		{name: "another value for ng", labels: labelled(whole, "ng", "true")},
		{name: "no agent", labels: without("ng.agent")},
		{name: "an agent that is no target", labels: labelled(whole, "ng.agent", "--rm")},
		{name: "a kind that is no kind", labels: labelled(whole, "ng.kind", "../worker")},
		{name: "a harness that is no harness ID", labels: labelled(whole, "ng.harness", "Not An ID")},
		{name: "a model a harness would read as a flag", labels: labelled(whole, "ng.model", "--flag")},
		{name: "an agent on a ticket", labels: onTicket.Labels(), want: onTicket, found: true},
		{name: "a ticket's shape started on a name", labels: labelled(onTicket, "ng.ticket", ""), want: asName, found: true},
		{name: "made before agents took tickets", labels: without("ng.ticket"), want: whole, found: true},
		{name: "another value for the ticket", labels: labelled(onTicket, "ng.ticket", "api-42")},
		{name: "a ticket on a target that is no ticket", labels: labelled(whole, "ng.ticket", "1")},
		{name: "an agent that clones a repo", labels: cloning.Labels(), want: cloning, found: true},
		{name: "made on a ticket before agents cloned", labels: withoutKeys(onTicket.Labels(), "ng.repo"), want: onTicket, found: true},
		{name: "a repo that is no address", labels: labelled(cloning, "ng.repo", "--upload-pack=x")},
		{name: "made before agents started on the default branch", labels: labelled(cloning, "ng.branch", "api-42"), want: cloning, found: true},
		{name: "an old branch label with no repo", labels: labelled(onTicket, "ng.branch", "api-42"), want: onTicket, found: true},
		{name: "a repo on an agent started on a name", labels: labelled(cloning, "ng.ticket", ""), want: clonesAsName, found: true},
		{name: "an agent that clones several repos", labels: several.Labels(), want: several, found: true},
		{name: "an agent on a ticket, with its title", labels: titled.Labels(), want: titled, found: true},
		{name: "a title with control characters", labels: labelled(onTicket, "ng.title", "read\x1b[2J a\nservice's files"), want: madeSafe, found: true},
		{name: "a title on an agent started on a name", labels: labelled(whole, "ng.title", "read a service's files"), want: whole, found: true},
		{name: "several repos, one of them no address", labels: labelled(cloning, "ng.repo", "https://github.com/northgain/api --upload-pack=x")},
		{name: "several repos and a main one", labels: withMain.Labels(), want: withMain, found: true},
		{name: "made before an agent had a main repo", labels: withoutKeys(withMain.Labels(), "ng.main"), want: several, found: true},
		{name: "a main repo that is not the first", labels: labelled(withMain, "ng.main", "git@github.com:northgain/web.git")},
		{name: "a main repo it does not clone", labels: labelled(withMain, "ng.main", "https://github.com/northgain/other")},
		{name: "a main repo and no repo", labels: labelled(whole, "ng.main", "https://github.com/northgain/api")},
		{name: "a main repo of one repo", labels: labelled(clonesAsName, "ng.main", "https://github.com/northgain/api")},
		{name: "ng's key for its harness's stash", labels: stashing.Labels(), want: stashing, found: true},
		{name: "a key ng does not bind", labels: labelled(stashing, "ng.stash-key", "Enter"), want: whole, found: true},
		{name: "a main repo on a ticket", labels: labelled(withMain, "ng.ticket", "1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := AgentFromLabels(tt.labels)

			if !reflect.DeepEqual(got, tt.want) || found != tt.found {
				t.Errorf("AgentFromLabels(%v) = %+v, %v, want %+v, %v", tt.labels, got, found, tt.want, tt.found)
			}
		})
	}
}

func withoutKeys(labels map[string]string, keys ...string) map[string]string {
	for _, key := range keys {
		delete(labels, key)
	}
	return labels
}

func TestAgentContainer_Listed(t *testing.T) {
	agent := Agent{Target: "42", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	tests := []struct {
		name      string
		container AgentContainer
		want      AgentState
		found     bool
	}{
		{name: "a running container runs", container: AgentContainer{State: ContainerRunning}, want: AgentRunning, found: true},
		{name: "a container that exited cleanly is stopped", container: AgentContainer{State: ContainerStopped}, want: AgentStopped, found: true},
		{name: "a container that exited with an error failed", container: AgentContainer{State: ContainerStopped, ExitCode: 1}, want: AgentFailed, found: true},
		{name: "a container Docker killed failed", container: AgentContainer{State: ContainerStopped, ExitCode: 137}, want: AgentFailed, found: true},
		{name: "a paused container keeps Docker's word", container: AgentContainer{State: ContainerState("paused"), ExitCode: 1}, want: AgentState("paused"), found: true},
		{name: "a container whose labels are not an agent's", container: AgentContainer{Name: "ng-42", Labels: ImageLabels()}},
		{name: "an agent's labels on a container named otherwise", container: AgentContainer{Name: "ng-43", Labels: agent.Labels()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			container := tt.container
			if container.Labels == nil {
				container.Name, container.Labels = agent.Container(), agent.Labels()
			}

			got, found := container.Listed()

			if found != tt.found || got.State != tt.want || (found && !reflect.DeepEqual(got.Agent, agent)) {
				t.Errorf("Listed() = %+v, %v, want %+v in state %q, %v", got, found, agent, tt.want, tt.found)
			}
		})
	}
}

func TestPlanStart_RunningAgentOnlyChecksItsLogin(t *testing.T) {
	existing := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	supported := StartSettings{Supported: []string{"alpha"}}
	tests := []struct {
		name     string
		asked    StartRequest
		settings StartSettings
		image    bool
		want     []StartAction
	}{
		{name: "asked for by target and kind alone", asked: StartRequest{}, settings: supported, image: true, want: []StartAction{CheckLogin}},
		{name: "asked for with its own harness and model", asked: StartRequest{Harness: "alpha", Model: "sonnet"}, settings: supported, image: true, want: []StartAction{CheckLogin}},
		{name: "with the base image gone", asked: StartRequest{}, settings: supported, want: []StartAction{CheckLogin}},
		{name: "on a harness this ng does not have, plans nothing", asked: StartRequest{}, image: true},
		{
			name: "after its harness was removed", asked: StartRequest{}, image: true, want: []StartAction{CheckLogin},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"beta"}},
		},
		{
			name:     "after the default harness and model changed",
			asked:    StartRequest{},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "beta", Added: []string{"beta"}, Harness: map[string]HarnessSettings{"alpha": {DefaultModel: "opus"}}},
			image:    true,
			want:     []StartAction{CheckLogin},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.asked.Target, tt.asked.Kind = "scratch", "worker"
			found := StartSnapshot{BaseImage: tt.image, Container: ContainerRunning, Harness: HarnessReady, Existing: existing}

			plan := PlanStart(tt.asked, tt.settings, found)

			if !reflect.DeepEqual(plan.Agent, existing) || !slices.Equal(plan.Actions, tt.want) || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want %+v with %v and nothing refused", plan, existing, tt.want)
			}
		})
	}
}

func TestPlanStart_Actions(t *testing.T) {
	asked := StartRequest{Target: "scratch", Kind: "worker"}
	settings := StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "beta", Added: []string{"alpha", "beta"}}
	existing := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	fresh := Agent{Target: "scratch", Kind: "worker", Harness: "beta"}
	tests := []struct {
		name  string
		found StartSnapshot
		agent Agent
		want  []StartAction
	}{
		{
			name:  "nothing exists",
			found: StartSnapshot{ServerArch: BaseImageArch},
			agent: fresh,
			want:  []StartAction{BuildBaseImage, CreateNetwork, CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "the base image exists",
			found: StartSnapshot{BaseImage: true},
			agent: fresh,
			want:  []StartAction{CreateNetwork, CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "the base image and the network exist",
			found: StartSnapshot{BaseImage: true, Network: true},
			agent: fresh,
			want:  []StartAction{CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a kind with its own Dockerfile builds its image on ng-base",
			found: StartSnapshot{ServerArch: BaseImageArch, KindImage: true, Network: true},
			agent: fresh,
			want:  []StartAction{BuildBaseImage, BuildKindImage, CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a kind whose own image is built builds nothing",
			found: StartSnapshot{BaseImage: true, KindImage: true, KindImageBuilt: true, Network: true},
			agent: fresh,
			want:  []StartAction{CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a hub that is down is brought up once the images are built and the network is made",
			found: StartSnapshot{ServerArch: BaseImageArch, KindImage: true, HubDown: true},
			agent: fresh,
			want:  []StartAction{BuildBaseImage, BuildKindImage, CreateNetwork, EnsureHub, CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a hub that is down is brought up before a stopped container starts",
			found: StartSnapshot{BaseImage: true, Network: true, HubDown: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: existing},
			agent: existing,
			want:  []StartAction{EnsureHub, StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a hub that is down makes the network it needs when it is gone",
			found: StartSnapshot{BaseImage: true, HubDown: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: existing},
			agent: existing,
			want:  []StartAction{CreateNetwork, EnsureHub, StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a running agent with the hub down brings only the hub up, then checks its login",
			found: StartSnapshot{BaseImage: true, Network: true, HubDown: true, Container: ContainerRunning, Harness: HarnessReady, Existing: existing},
			agent: existing,
			want:  []StartAction{EnsureHub, CheckLogin},
		},
		{
			name:  "a stopped container whose network is there creates none",
			found: StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: existing},
			agent: existing,
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a stopped container whose harness never came up starts it afresh",
			found: StartSnapshot{BaseImage: true, Container: ContainerStopped, Existing: existing},
			agent: existing,
			want:  []StartAction{StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a container stopped with its harness up resumes it",
			found: StartSnapshot{BaseImage: true, Container: ContainerStopped, Harness: HarnessReady, Existing: existing},
			agent: existing,
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a stopped container whose harness came up in an earlier run resumes it",
			found: StartSnapshot{BaseImage: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: existing},
			agent: existing,
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a stopped container whose base image is gone builds nothing",
			found: StartSnapshot{Container: ContainerStopped, Harness: HarnessReady, Existing: existing},
			agent: existing,
			want:  []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a running container whose harness never came up starts it",
			found: StartSnapshot{BaseImage: true, Container: ContainerRunning, Existing: existing},
			agent: existing,
			want:  []StartAction{StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a running container whose harness has not come up since it started resumes it",
			found: StartSnapshot{BaseImage: true, Container: ContainerRunning, Harness: HarnessWasReady, Existing: existing},
			agent: existing,
			want:  []StartAction{ResumeHarness, WaitForReady, CheckLogin},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(asked, settings, tt.found)

			if !reflect.DeepEqual(plan.Agent, tt.agent) || !slices.Equal(plan.Actions, tt.want) || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want %+v with actions %v and nothing refused", plan, tt.agent, tt.want)
			}
		})
	}
}

func TestPlanStart_RefusesEnvThatSetsALoginsVariableBeforeLookingUpATicket(t *testing.T) {
	settings := StartSettings{
		Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"},
		Harness: map[string]HarnessSettings{"alpha": {Env: map[string]string{"ALPHA_TOKEN": "old"}}},
		Secrets: map[string][]string{"alpha": {"ALPHA_TOKEN"}},
	}
	existing := Agent{Target: "api-42", Kind: "worker", Harness: "alpha"}
	tests := []struct {
		name        string
		found       StartSnapshot
		wantRefused bool
	}{
		{name: "a new agent on a ticket", found: StartSnapshot{}, wantRefused: true},
		{name: "a stopped agent", found: StartSnapshot{Container: ContainerStopped, Harness: HarnessReady, Existing: existing}, wantRefused: true},
		{name: "a running agent whose harness never came up", found: StartSnapshot{Container: ContainerRunning, Harness: HarnessNeverReady, Existing: existing}, wantRefused: true},
		{name: "a ready agent, whose harness is not started again", found: StartSnapshot{Container: ContainerRunning, Harness: HarnessReady, Existing: existing}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(StartRequest{Target: "api-42", Kind: "worker"}, settings, tt.found)

			if refused := plan.Refused != nil && plan.Refused.Summary == "The env of alpha sets ALPHA_TOKEN, which a login travels in"; refused != tt.wantRefused || plan.ReadTicket != "" {
				t.Errorf("PlanStart() = %+v, want refused %t and no ticket looked up", plan, tt.wantRefused)
			}
		})
	}
}

func TestPlanStart_RefusesToBuildTheBaseImageOnAServerItCannotRunOn(t *testing.T) {
	asked := StartRequest{Target: "scratch", Kind: "worker"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}}

	plan := PlanStart(asked, settings, StartSnapshot{ServerArch: "amd64"})

	assertRefused(t, plan, Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng runs agents on Apple silicon only",
		Detail:   "Docker's server is amd64, and ng-base is built for arm64",
	})
}

func TestPlanStart_NewAgentHarnessAndModel(t *testing.T) {
	models := map[string]HarnessSettings{"alpha": {DefaultModel: "sonnet"}}
	tests := []struct {
		name     string
		asked    StartRequest
		settings StartSettings
		harness  string
		model    string
		refused  Diagnostic
	}{
		{
			name:     "the harness asked for wins over the default",
			asked:    StartRequest{Harness: "alpha"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "beta", Added: []string{"alpha", "beta"}, Harness: models},
			harness:  "alpha",
			model:    "sonnet",
		},
		{
			name:     "the default wins over the only added harness",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "alpha", Added: []string{"alpha"}, Harness: models},
			harness:  "alpha",
			model:    "sonnet",
		},
		{
			name:     "the only added harness",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"beta"}, Harness: models},
			harness:  "beta",
		},
		{
			name:     "the only added harness, added twice",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"beta", "beta"}},
			harness:  "beta",
		},
		{
			name:     "the only added harness ng has",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"gamma", "beta"}},
			harness:  "beta",
		},
		{
			name:     "the only added harness is one ng does not have",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"gamma", "Not An ID"}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "No harness ng has is added",
				Detail:   `added: gamma, "Not An ID"`,
				Fix:      "ng harness add <harness>",
			},
		},
		{
			name:     "the model asked for wins over the harness's default",
			asked:    StartRequest{Model: "opus"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}, Harness: models},
			harness:  "alpha",
			model:    "opus",
		},
		{
			name:     "a model with every character a model may hold",
			asked:    StartRequest{Model: "a/B.c_d:e@f[1]-2"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}},
			harness:  "alpha",
			model:    "a/B.c_d:e@f[1]-2",
		},
		{
			name:     "a model asked for that a harness would read as a flag",
			asked:    StartRequest{Model: "--flag"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "The model's name cannot be used",
				Detail:   "a model starts with a letter or a digit, and holds only letters, digits and . _ : / @ [ ] -",
			},
		},
		{
			name:     "a default model with a space",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}, Harness: map[string]HarnessSettings{"alpha": {DefaultModel: "son net"}}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "The default model of alpha cannot be used",
				Detail:   "a model starts with a letter or a digit, and holds only letters, digits and . _ : / @ [ ] -",
				Fix:      "set default_model under [harness.alpha] in config.toml",
			},
		},
		{
			name:     "a harness asked for that is not added",
			asked:    StartRequest{Harness: "beta"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "beta is not an added harness",
				Detail:   "added: alpha",
				Fix:      "ng harness add beta",
			},
		},
		{
			name:     "a harness asked for that ng does not have",
			asked:    StartRequest{Harness: "gamma"},
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha"}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  `ng has no harness named "gamma"`,
				Detail:   "ng has: alpha, beta",
			},
		},
		{
			name:     "a default that ng does not have",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "gamma", Added: []string{"alpha"}},
			refused: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  `default_harness is gamma, and ng has no harness named "gamma"`,
				Detail:   "ng has: alpha, beta",
				Fix:      "set default_harness in config.toml to a harness ng has",
			},
		},
		{
			name:     "a default that is not added",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, DefaultHarness: "beta", Added: []string{"alpha"}},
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
				Summary:  "No harness ng has is added",
				Detail:   "added: none",
				Fix:      "ng harness add <harness>",
			},
		},
		{
			name:     "several added and no default",
			settings: StartSettings{Supported: []string{"alpha", "beta"}, Added: []string{"alpha", "beta"}},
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
			tt.asked.Target, tt.asked.Kind = "42", "worker"

			plan := PlanStart(tt.asked, tt.settings, StartSnapshot{BaseImage: true})

			if tt.refused != (Diagnostic{}) {
				assertRefused(t, plan, tt.refused)
				return
			}
			want := Agent{Target: "42", Kind: "worker", Harness: tt.harness, Model: tt.model}
			if !reflect.DeepEqual(plan.Agent, want) || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want %+v and nothing refused", plan, want)
			}
		})
	}
}

func TestPlanStart_RefusesAnAgentThatDiffers(t *testing.T) {
	existing := Agent{Target: "42", Kind: "worker", Harness: "alpha", Model: "sonnet"}
	noModel := existing
	noModel.Model = ""
	otherHarnessOrModel := func(detail string) Diagnostic {
		return Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonAlreadyExists,
			Summary:  "worker 42 already exists with another harness or model",
			Detail:   detail,
			Fix:      "ng rm 42",
		}
	}
	notThisAgent := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  "A container named ng-42 exists, and it is not agent 42",
		Detail:   "its labels do not record this agent, so ng leaves it alone; remove or rename it to use this name",
	}
	tests := []struct {
		name     string
		asked    StartRequest
		added    []string
		state    ContainerState
		existing Agent
		want     Diagnostic
	}{
		{
			name:     "another kind",
			asked:    StartRequest{Kind: "griller"},
			state:    ContainerRunning,
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "worker 42 already exists",
				Detail:   "one agent per issue or name, whatever its kind",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "another harness asked for that is not added",
			asked:    StartRequest{Kind: "worker", Harness: "beta"},
			state:    ContainerRunning,
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonAlreadyExists,
				Summary:  "worker 42 already exists with another harness or model",
				Detail:   "it has alpha with model sonnet, and an agent keeps the harness and model it started with",
			},
		},
		{
			name:     "another kind and a harness ng does not have",
			asked:    StartRequest{Kind: "griller", Harness: "gamma"},
			state:    ContainerRunning,
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  `ng has no harness named "gamma"`,
				Detail:   "ng has: alpha, beta",
			},
		},
		{
			name:     "a model asked for of an existing agent, that a harness would read as a flag",
			asked:    StartRequest{Kind: "worker", Model: "--flag"},
			state:    ContainerRunning,
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "The model's name cannot be used",
				Detail:   "a model starts with a letter or a digit, and holds only letters, digits and . _ : / @ [ ] -",
			},
		},
		{
			name:     "another harness asked for",
			asked:    StartRequest{Kind: "worker", Harness: "beta"},
			added:    []string{"alpha", "beta"},
			state:    ContainerRunning,
			existing: existing,
			want:     otherHarnessOrModel("it has alpha with model sonnet, and an agent keeps the harness and model it started with"),
		},
		{
			name:     "another model asked for of a stopped agent",
			asked:    StartRequest{Kind: "worker", Model: "opus"},
			state:    ContainerStopped,
			existing: existing,
			want:     otherHarnessOrModel("it has alpha with model sonnet, and an agent keeps the harness and model it started with"),
		},
		{
			name:     "a model asked for of an agent on its harness's default",
			asked:    StartRequest{Kind: "worker", Model: "sonnet"},
			state:    ContainerStopped,
			existing: noModel,
			want:     otherHarnessOrModel("it has alpha with its default model, and an agent keeps the harness and model it started with"),
		},
		{
			name:     "a container whose labels record another agent",
			asked:    StartRequest{Kind: "worker"},
			state:    ContainerStopped,
			existing: Agent{Target: "43", Kind: "worker", Harness: "alpha", Model: "sonnet"},
			want:     notThisAgent,
		},
		{
			name:     "a container in a state ng does not start from",
			asked:    StartRequest{Kind: "worker"},
			state:    "paused",
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "worker 42 cannot be started from where its container stands",
				Detail:   "its container is paused",
			},
		},
		{
			name:     "a harness asked for of an existing agent, that ng does not have",
			asked:    StartRequest{Kind: "worker", Harness: "gamma"},
			state:    ContainerRunning,
			existing: existing,
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  `ng has no harness named "gamma"`,
				Detail:   "ng has: alpha, beta",
			},
		},
		{
			name:     "a stopped agent whose harness ng no longer has",
			asked:    StartRequest{Kind: "worker"},
			state:    ContainerStopped,
			existing: Agent{Target: "42", Kind: "worker", Harness: "gamma"},
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  `ng has no harness named "gamma"`,
				Detail:   "ng has: alpha, beta",
				Fix:      "ng rm 42",
			},
		},
		{
			name:     "a stopped agent whose harness is no longer added",
			asked:    StartRequest{Kind: "worker"},
			state:    ContainerStopped,
			existing: Agent{Target: "42", Kind: "worker", Harness: "beta"},
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "beta is not an added harness",
				Detail:   "added: alpha",
				Fix:      "ng harness add beta",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.asked.Target = "42"
			if tt.added == nil {
				tt.added = []string{"alpha"}
			}
			found := StartSnapshot{BaseImage: true, Container: tt.state, Existing: tt.existing}

			plan := PlanStart(tt.asked, StartSettings{Supported: []string{"alpha", "beta"}, Added: tt.added}, found)

			assertRefused(t, plan, tt.want)
		})
	}
}

func TestPlanStart_RefusesANameThatCannotBeUsed(t *testing.T) {
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}}
	tests := []struct {
		name  string
		asked StartRequest
		found StartSnapshot
		want  Diagnostic
	}{
		{
			name:  "a target that is no agent's name",
			asked: StartRequest{Target: "hub", Kind: "worker"},
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "The agent's name cannot be used",
				Detail:   "an agent is named by an issue number, or by up to 31 lowercase letters, digits and dashes that start with a letter and are not a name ng keeps for itself",
			},
		},
		{
			name:  "a kind that is no kind's name, of an agent that runs",
			asked: StartRequest{Target: "42", Kind: "../worker"},
			found: StartSnapshot{Container: ContainerRunning, Harness: HarnessReady, Existing: Agent{Target: "42", Kind: "../worker", Harness: "alpha"}},
			want: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "The kind's name cannot be used",
				Detail:   "a kind is up to 31 lowercase letters, digits and dashes, and starts with a letter",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(tt.asked, settings, tt.found)

			assertRefused(t, plan, tt.want)
		})
	}
}

func assertRefused(t *testing.T, plan StartPlan, want Diagnostic) {
	t.Helper()
	if !reflect.DeepEqual(plan.Agent, Agent{}) || len(plan.Actions) != 0 {
		t.Errorf("PlanStart() = %+v, want no agent and nothing planned", plan)
	}
	if plan.Refused == nil || *plan.Refused != want {
		t.Errorf("PlanStart() refused with %+v, want %+v", plan.Refused, want)
	}
}

func TestAgentNamed(t *testing.T) {
	tests := []struct {
		name  string
		agent Agent
		want  string
	}{
		{name: "the kind, then the target", agent: Agent{Target: "scratch", Kind: "worker"}, want: "worker scratch"},
		{name: "the target alone when the kind is not known", agent: Agent{Target: "scratch"}, want: "scratch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.agent.Named(); got != tt.want {
				t.Errorf("Named() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanStopAndPlanRemove(t *testing.T) {
	worker := Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		name        string
		state       ContainerState
		wantStop    []EndAction
		wantRefused bool
		wantRemove  []EndAction
	}{
		{name: "running", state: ContainerRunning, wantStop: []EndAction{StopContainer}, wantRemove: []EndAction{RemoveContainer}},
		{name: "stopped", state: ContainerStopped, wantRemove: []EndAction{RemoveContainer}},
		{name: "missing", state: ContainerMissing},
		{name: "in a state Docker names otherwise", state: ContainerState("dead"), wantRefused: true, wantRemove: []EndAction{RemoveContainer}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stop, refused := PlanStop(worker, tt.state)
			remove, removeRefused := PlanRemove(worker, tt.state, "ng-hub", nil)

			if !slices.Equal(stop, tt.wantStop) || (refused != nil) != tt.wantRefused {
				t.Errorf("PlanStop(%q) = %v, %+v, want %v and refused %t", tt.state, stop, refused, tt.wantStop, tt.wantRefused)
			}
			if !slices.Equal(remove, tt.wantRemove) || removeRefused != nil {
				t.Errorf("PlanRemove(%q) = %v, %+v, want %v", tt.state, remove, removeRefused, tt.wantRemove)
			}
		})
	}
}

func TestPlanStop_RefusalSaysToRemoveTheAgent(t *testing.T) {
	_, refused := PlanStop(Agent{Target: "scratch", Kind: "worker"}, ContainerState("dead"))

	want := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "worker scratch cannot be stopped from where its container stands",
		Detail:   "its container is dead",
		Fix:      "ng rm scratch",
	}
	if refused == nil || *refused != want {
		t.Errorf("PlanStop() refused %+v, want %+v", refused, want)
	}
}

func TestPlanStart_Ticket(t *testing.T) {
	listed := Repo{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}, Repos: []Repo{listed}}
	api := TrackerFile{Tracker: "github-projects", Path: "/config/trackers/github-projects/api.toml", Level: TrackerOnMac, Prefix: "api"}
	defined := TrackerIndex{Winners: map[string]TrackerFile{"api": api}}
	ticket := &TicketOn{Ticket: Ticket{Prefix: "api", Number: 42}, Tracker: api}
	// Every agent here reaches this ng's hub, which could not be read, so no plan of an agent already made syncs it.
	token := HashToken(NewSecret("a token"))
	onTicket := Agent{Target: "api-42", Kind: "worker", Harness: "alpha", OnTicket: true, Hub: "ng-hub", HubToken: token}
	asName := Agent{Target: "api-42", Kind: "worker", Harness: "alpha", Hub: "ng-hub", HubToken: token}
	cloning := onTicket
	cloning.Repos = []Repo{listed}
	// A new agent's token is made as its container is, after the plan.
	titled := cloning
	titled.TicketTitle, titled.HubToken = "Fix it", TokenHash{}
	// The tracker names the repo by another of its addresses, and the agent clones the one ng lists.
	got := TicketDetails{Title: "Fix it", Repo: Repo{URL: "https://github.com/northgain/api", Name: "github.com/northgain/api", Site: "https://github.com"}}
	built := StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}}
	unlisted := got
	unlisted.Repo = Repo{URL: "https://github.com/northgain/web", Name: "github.com/northgain/web", Site: "https://github.com"}
	clash := Diagnostic{Severity: SeverityError, Reason: ReasonAlreadyExists, Summary: `two tracker files define the prefix "api"`, Detail: "a and b"}
	inRoot := []KindDir{{Level: KindInRoot, Path: ".ng/agents/worker/"}}
	told := func(found StartSnapshot) StartSnapshot {
		found.TicketStarted = true
		return found
	}
	outdated := &TrackerSeed{Name: "github-projects", Dir: "/config/trackers/github-projects", Files: []ShippedFile{{State: ShippedOutdated}}}
	tests := []struct {
		name     string
		target   string
		found    StartSnapshot
		agent    Agent
		ticket   *TicketOn
		details  *TicketDetails
		dirs     []KindDir
		want     []StartAction
		read     TicketRead
		warnings []Diagnostic
		// outdated is the warning StartTicket gives as it runs the script.
		outdated *Diagnostic
		refused  *Diagnostic
	}{
		{
			name:    "a new agent on a defined prefix clones the repo ng lists, and tells its tracker last",
			target:  "api-42",
			found:   built,
			agent:   titled,
			ticket:  ticket,
			details: &got,
			dirs:    inRoot,
			want:    []StartAction{CreateContainer, SyncHub, StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:   "a new agent on a ticket's shape asks for its ticket first",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true},
			agent:  Agent{Target: "api-42", Kind: "worker", Harness: "alpha", Hub: "ng-hub"},
			read:   ReadTicketDetails,
		},
		{
			name:   "a new agent on a ticket in a repo ng does not list is refused",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: defined, Ticket: &unlisted}},
			refused: &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "api-42 is in github.com/northgain/web, which is not one of the repos ng works on",
				Fix:      "ng repo add https://github.com/northgain/web",
			},
		},
		{
			name:   "a ticket's shape whose prefix no file defines is a name",
			target: "web-1",
			found:  built,
			agent:  Agent{Target: "web-1", Kind: "worker", Harness: "alpha", Repos: []Repo{listed}, Hub: "ng-hub"},
			dirs:   []KindDir{{Level: KindInRoot, Path: ".ng/agents/worker/"}},
			want:   []StartAction{CreateContainer, SyncHub, StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:   "an agent started on a name stays one after its prefix is defined",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: asName, Lookup: &TicketLookup{Prefixes: defined}},
			agent:  asName,
			want:   []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:    "an agent on a ticket whose harness never came up finishes its clone first, and tells its tracker last",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Existing: cloning, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}},
			agent:   cloning,
			ticket:  ticket,
			details: &got,
			dirs:    inRoot,
			want:    []StartAction{StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:    "a running agent on a ticket whose harness never came up finishes its clone first",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Existing: cloning, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}},
			agent:   cloning,
			ticket:  ticket,
			details: &got,
			dirs:    inRoot,
			want:    []StartAction{SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:   "an agent on a ticket whose harness never came up asks for its ticket first",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Existing: cloning},
			agent:  cloning,
			read:   ReadTicketDetails,
		},
		{
			name:   "an agent on a ticket whose harness never came up is refused when its ticket is now in another repo",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Existing: cloning, Lookup: &TicketLookup{Prefixes: defined, Ticket: &unlisted}},
			refused: &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "api-42 is now in github.com/northgain/web, but worker api-42 cloned github.com/northgain/api",
				Detail:   "/config/trackers/github-projects/api.toml defines the prefix api",
				Fix:      "ng rm api-42, then start it again",
			},
		},
		{
			name:   "an agent on a ticket whose harness came up never clones",
			target: "api-42",
			found:  told(StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: cloning}),
			agent:  cloning,
			want:   []StartAction{StartContainer, SetGitIdentity, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:    "an agent on a ticket made before agents cloned starts its harness with no clone",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Existing: onTicket, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}},
			agent:   onTicket,
			ticket:  ticket,
			details: &got,
			want:    []StartAction{StartContainer, StartHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:   "a stopped agent on a ticket whose tracker was told is started again without it",
			target: "api-42",
			found:  told(StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: onTicket}),
			agent:  onTicket,
			want:   []StartAction{StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:   "a ready agent on a ticket whose tracker was told only checks its login",
			target: "api-42",
			found:  told(StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket}),
			agent:  onTicket,
			want:   []StartAction{CheckLogin},
		},
		{
			name:   "a ready agent on a ticket whose tracker was never told asks only for its tracker",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket},
			agent:  onTicket,
			read:   ReadTicketTracker,
		},
		{
			name:   "a ready agent on a ticket whose tracker was never told tells it once its login is checked",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{Prefixes: defined}},
			agent:  onTicket,
			ticket: ticket,
			want:   []StartAction{CheckLogin, StartTicket},
		},
		{
			name:     "a ready agent whose tracker was never told warns its tracker on this Mac is outdated as it tells it, since that runs the script",
			target:   "api-42",
			found:    StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{Prefixes: defined, Seed: outdated}},
			agent:    onTicket,
			ticket:   ticket,
			want:     []StartAction{CheckLogin, StartTicket},
			outdated: TrackerOutdated(outdated),
		},
		{
			name:    "a new agent whose outdated tracker was read leaves the warning to the read, so it is given once",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got, Seed: outdated}},
			agent:   titled,
			ticket:  ticket,
			details: &got,
			dirs:    inRoot,
			want:    []StartAction{CreateContainer, SyncHub, StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:   "a ready agent whose tracker was told runs no script, so no outdated tracker is warned of",
			target: "api-42",
			found:  told(StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{Prefixes: defined, Seed: outdated}}),
			agent:  onTicket,
			want:   []StartAction{CheckLogin},
		},
		{
			name:   "a stopped agent on a ticket whose tracker was never told tells it once its login is checked",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: cloning, Lookup: &TicketLookup{Prefixes: defined}},
			agent:  cloning,
			ticket: ticket,
			want:   []StartAction{StartContainer, SetGitIdentity, ResumeHarness, WaitForReady, CheckLogin, StartTicket},
		},
		{
			name:    "an agent on a ticket whose harness never came up but whose tracker was told gets its ticket and tells no one",
			target:  "api-42",
			found:   told(StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Existing: cloning, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}}),
			agent:   cloning,
			details: &got,
			dirs:    inRoot,
			want:    []StartAction{StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:   "a ready agent on a harness ng does not support checks no login, so tells no tracker",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: Agent{Target: "api-42", Kind: "worker", Harness: "gone", OnTicket: true, Hub: "ng-hub", HubToken: token}},
			agent:  Agent{Target: "api-42", Kind: "worker", Harness: "gone", OnTicket: true, Hub: "ng-hub", HubToken: token},
		},
		{
			name:   "an agent whose tracker files could not be read starts, and warns once why its tracker is not told",
			target: "api-42",
			found: StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{
				Prefixes: defined,
				Unread: []Diagnostic{
					{Severity: SeverityError, Reason: ReasonCheckFailed, Summary: "web could not be read", Detail: "no mirror", Fix: "ng setup"},
					{Severity: SeverityError, Reason: ReasonCheckFailed, Summary: "docs could not be read"},
				},
			}},
			agent: onTicket,
			want:  []StartAction{CheckLogin},
			warnings: []Diagnostic{{
				Severity: SeverityWarning,
				Reason:   ReasonCheckFailed,
				Summary:  "No tracker will be told work on api-42 has begun, since ng cannot tell which tracker it is on",
				Detail:   "web could not be read: no mirror; docs could not be read",
				Fix:      "ng setup, then ng start worker api-42",
			}},
		},
		{
			name:   "an agent whose prefix no file defines any more starts, and warns its tracker is not told",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{}},
			agent:  onTicket,
			want:   []StartAction{CheckLogin},
			warnings: []Diagnostic{{
				Severity: SeverityWarning,
				Reason:   ReasonNotFound,
				Summary:  "No tracker will be told work on api-42 has begun, since ng cannot tell which tracker it is on",
				Detail:   "no tracker file defines the prefix api",
				Fix:      "ng start worker api-42 tells it again",
			}},
		},
		{
			name:   "an agent whose prefix two files define starts, and warns why its tracker is not told",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, Existing: onTicket, Lookup: &TicketLookup{Prefixes: TrackerIndex{Clashes: map[string]Diagnostic{"api": clash}}}},
			agent:  onTicket,
			want:   []StartAction{CheckLogin},
			warnings: []Diagnostic{{
				Severity: SeverityWarning,
				Reason:   ReasonAlreadyExists,
				Summary:  "No tracker will be told work on api-42 has begun, since ng cannot tell which tracker it is on",
				Detail:   `two tracker files define the prefix "api": a and b`,
				Fix:      "ng start worker api-42 tells it again",
			}},
		},
		{
			name:   "an agent on a ticket whose harness never came up is refused when no file defines its prefix any more",
			target: "api-42",
			found:  StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Existing: cloning, Lookup: &TicketLookup{}},
			refused: &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonNotFound,
				Summary:  "worker api-42 cannot be handed its ticket, because no tracker file defines the prefix api",
				Fix:      "define api in a tracker file again, or ng rm api-42",
			},
		},
		{
			name:    "an agent on a ticket whose harness never came up is refused when two files define its prefix",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Existing: cloning, Lookup: &TicketLookup{Prefixes: TrackerIndex{Clashes: map[string]Diagnostic{"api": clash}}}},
			refused: &clash,
		},
		{
			name:    "a new agent on a prefix two files define is refused",
			target:  "api-42",
			found:   StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: TrackerIndex{Clashes: map[string]Diagnostic{"api": clash}}}},
			refused: &clash,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.found.GitIdentity = &GitIdentity{Name: "Dev", Email: "dev@example.com"}
			tt.found.Hub, tt.found.HubRead = "ng-hub", true
			plan := PlanStart(StartRequest{Target: tt.target, Kind: "worker"}, settings, tt.found)

			if !reflect.DeepEqual(plan.Agent, tt.agent) || !slices.Equal(plan.Actions, tt.want) || !reflect.DeepEqual(plan.Ticket, tt.ticket) || plan.ReadTicket != tt.read ||
				plan.Details != tt.details || !slices.Equal(plan.KindDirs, tt.dirs) || !slices.Equal(plan.Warnings, tt.warnings) || !reflect.DeepEqual(plan.Refused, tt.refused) ||
				!reflect.DeepEqual(plan.Outdated, tt.outdated) {
				t.Errorf("PlanStart() = %+v,\nwant %+v on %+v with details %+v, kind folders %+v, actions %v, read %q, warnings %+v, refused %+v, outdated %+v",
					plan, tt.agent, tt.ticket, tt.details, tt.dirs, tt.want, tt.read, tt.warnings, tt.refused, tt.outdated)
			}
		})
	}
}

func TestPlanStart_GitIdentity(t *testing.T) {
	listed := Repo{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}, Repos: []Repo{listed}}
	cloning := Agent{Target: "api-42", Kind: "worker", Harness: "alpha", OnTicket: true, Repos: []Repo{listed}}
	ready := StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, TicketStarted: true, Existing: cloning}
	gone := cloning
	gone.Harness = "gone"
	me := GitIdentity{Name: "Dev", Email: "dev@example.com"}
	personal := GitIdentity{Name: "Dev at Home", Email: "dev@home.example"}
	noIdentity := func(summary, fix string) *Diagnostic {
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  summary,
			Detail:   "an agent that clones a repo commits with the name and email of the [git] table of config.toml, and of this Mac's global git config for any it leaves out",
			Fix:      fix,
		}
	}
	tests := []struct {
		name     string
		target   string
		config   GitIdentity
		identity *GitIdentity
		existing StartSnapshot
		want     []StartAction
		set      GitIdentity
		read     bool
		refused  *Diagnostic
	}{
		{
			name:     "a ready agent that clones a repo asks for the Mac's name and email until they are read",
			target:   "api-42",
			existing: ready,
			read:     true,
		},
		{
			name:     "a ready agent that clones a repo is given the Mac's name and email again before its login is checked",
			target:   "api-42",
			identity: &me,
			existing: ready,
			want:     []StartAction{SetGitIdentity, CheckLogin},
			set:      me,
		},
		{
			name:     "a ready agent that clones a repo on a harness ng no longer has is still given the Mac's name and email",
			target:   "api-42",
			identity: &me,
			existing: StartSnapshot{BaseImage: true, Network: true, Container: ContainerRunning, Harness: HarnessReady, TicketStarted: true, Existing: gone},
			want:     []StartAction{SetGitIdentity},
			set:      me,
		},
		{
			name:     "a stopped agent that clones a repo is given the Mac's name and email once its sandbox runs",
			target:   "api-42",
			identity: &me,
			existing: StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, TicketStarted: true, Existing: cloning},
			want:     []StartAction{StartContainer, SetGitIdentity, ResumeHarness, WaitForReady, CheckLogin},
			set:      me,
		},
		{
			name:     "an agent that clones a repo is refused when the Mac's git has no name",
			target:   "api-42",
			identity: &GitIdentity{Email: "dev@example.com"},
			existing: ready,
			refused:  noIdentity("No name for the agent to commit with: neither config.toml's [git] nor git on this Mac sets one", `git config --global user.name "Your Name", or set name under [git] in config.toml`),
		},
		{
			name:     "an agent that clones a repo is refused when the Mac's git has no email",
			target:   "api-42",
			identity: &GitIdentity{Name: "Dev"},
			existing: ready,
			refused:  noIdentity("No email for the agent to commit with: neither config.toml's [git] nor git on this Mac sets one", "git config --global user.email you@example.com, or set email under [git] in config.toml"),
		},
		{
			name:     "an agent that clones a repo is refused naming both when the Mac's git has neither",
			target:   "api-42",
			identity: &GitIdentity{},
			existing: ready,
			refused: noIdentity("No name or email for the agent to commit with: neither config.toml's [git] nor git on this Mac sets them",
				`git config --global user.name "Your Name" && git config --global user.email you@example.com, or set name and email under [git] in config.toml`),
		},
		{
			name:     "an agent that clones a repo is refused when the Mac's git name holds a control character",
			target:   "api-42",
			identity: &GitIdentity{Name: "Dev\x1b[2J", Email: "dev@example.com"},
			existing: ready,
			refused: &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "Git on this Mac has a user.name with a control character, which the agent cannot commit with",
				Detail:   "an agent commits with one line of text, which ng shows on every start",
				Fix:      `git config --global user.name "Your Name", or set name under [git] in config.toml`,
			},
		},
		{
			name:     "an agent that clones a repo commits as the name and email of config.toml, and never asks for the Mac's",
			target:   "api-42",
			config:   personal,
			existing: ready,
			want:     []StartAction{SetGitIdentity, CheckLogin},
			set:      personal,
		},
		{
			name:     "config.toml with only an email still asks for the Mac's name",
			target:   "api-42",
			config:   GitIdentity{Email: personal.Email},
			existing: ready,
			read:     true,
		},
		{
			name:     "config.toml's name wins over the Mac's, which gives the email",
			target:   "api-42",
			config:   GitIdentity{Name: personal.Name},
			identity: &me,
			existing: ready,
			want:     []StartAction{SetGitIdentity, CheckLogin},
			set:      GitIdentity{Name: personal.Name, Email: me.Email},
		},
		{
			name:     "config.toml's email is used with the Mac's name",
			target:   "api-42",
			config:   GitIdentity{Email: personal.Email},
			identity: &me,
			existing: ready,
			want:     []StartAction{SetGitIdentity, CheckLogin},
			set:      GitIdentity{Name: me.Name, Email: personal.Email},
		},
		{
			name:     "an agent that clones a repo is refused when neither config.toml nor the Mac's git has an email",
			target:   "api-42",
			config:   GitIdentity{Name: personal.Name},
			identity: &GitIdentity{},
			existing: ready,
			refused:  noIdentity("No email for the agent to commit with: neither config.toml's [git] nor git on this Mac sets one", "git config --global user.email you@example.com, or set email under [git] in config.toml"),
		},
		{
			name:     "an agent that clones no repo needs no name or email",
			target:   "scratch",
			existing: StartSnapshot{BaseImage: true, Network: true},
			want:     []StartAction{CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := tt.existing
			found.GitIdentity = tt.identity
			wanted := settings
			wanted.Git = tt.config

			plan := PlanStart(StartRequest{Target: tt.target, Kind: "worker", Repos: RepoChoice{Pick: ReposNone}}, wanted, found)

			if !slices.Equal(plan.Actions, tt.want) || plan.GitIdentity != tt.set || plan.ReadGitIdentity != tt.read || !reflect.DeepEqual(plan.Refused, tt.refused) {
				t.Errorf("PlanStart() = actions %v, identity %+v, read %v, refused %+v,\nwant %v, %+v, %v, %+v",
					plan.Actions, plan.GitIdentity, plan.ReadGitIdentity, plan.Refused, tt.want, tt.set, tt.read, tt.refused)
			}
		})
	}
}

func TestParseActivity(t *testing.T) {
	tests := []struct {
		name string
		data string
		want Activity
	}{
		{name: "working", data: `{"state":"working"}`, want: Activity{State: AgentWorking}},
		{name: "waiting", data: `{"state":"waiting"}`, want: Activity{State: AgentWaiting}},
		{name: "done", data: `{"state":"done"}`, want: Activity{State: AgentDone}},
		{name: "blocked on a question", data: `{"state":"blocked","blocked_on":"question","message":"Tea?"}`, want: Activity{State: AgentBlocked, BlockedOn: BlockedOnQuestion, Message: "Tea?"}},
		{name: "blocked on an error", data: `{"state":"blocked","blocked_on":"error","message":"Usage limit reached."}`, want: Activity{State: AgentBlocked, BlockedOn: BlockedOnError, Message: "Usage limit reached."}},
		{name: "a message cannot drive the terminal or take a second line", data: `{"state":"blocked","blocked_on":"question","message":"\u001b[2JTea\r\n\tor  coffee?"}`, want: Activity{State: AgentBlocked, BlockedOn: BlockedOnQuestion, Message: "[2JTea or coffee?"}},
		{name: "a message longer than the signal allows is cut at a whole character", data: `{"state":"blocked","blocked_on":"question","message":"x` + strings.Repeat("é", 2048) + `"}`, want: Activity{State: AgentBlocked, BlockedOn: BlockedOnQuestion, Message: "x" + strings.Repeat("é", 1023)}},
		{name: "only a blocked agent has a message", data: `{"state":"done","blocked_on":"error","message":"no"}`, want: Activity{State: AgentDone}},
		{name: "blocked on nothing ng knows", data: `{"state":"blocked","blocked_on":"mood"}`},
		{name: "a state only a container has", data: `{"state":"failed"}`},
		{name: "not JSON", data: `working`},
		{name: "nothing", data: ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseActivity([]byte(tt.data)); got != tt.want {
				t.Errorf("ParseActivity(%q) = %+v, want %+v", tt.data, got, tt.want)
			}
		})
	}
}

func TestAgentState_Runs(t *testing.T) {
	for state, want := range map[AgentState]bool{
		AgentRunning: true, AgentWorking: true, AgentBlocked: true, AgentWaiting: true, AgentDone: true,
		AgentStopped: false, AgentFailed: false, "paused": false,
	} {
		if got := state.runs(); got != want {
			t.Errorf("%q runs: %t, want %t", state, got, want)
		}
	}
}

func TestStartPlanSteps(t *testing.T) {
	worker := Agent{Target: "ng-7", Kind: "worker", Harness: "alpha", Repos: []Repo{{Name: "github.com/northgain/cli"}}}
	ticket := &TicketOn{Ticket: Ticket{Prefix: "ng", Number: 7}, Tracker: TrackerFile{Tracker: "github"}}
	tests := []struct {
		name string
		plan StartPlan
		want StartSteps
	}{
		{
			name: "creating the network is part of creating the container",
			plan: StartPlan{Agent: worker, Actions: []StartAction{CreateNetwork, CreateContainer, StartContainer}},
			want: StartSteps{
				{Name: "Creating ng-ng-7", Actions: []StartAction{CreateNetwork, CreateContainer}},
				{Name: "Starting the sandbox", Actions: []StartAction{StartContainer}},
			},
		},
		{
			name: "creating the network is part of bringing up the hub, which needs it first",
			plan: StartPlan{Agent: worker, Actions: []StartAction{CreateNetwork, EnsureHub, CreateContainer}},
			want: StartSteps{
				{Name: "Bringing up the hub", Actions: []StartAction{CreateNetwork, EnsureHub}},
				{Name: "Creating ng-ng-7", Actions: []StartAction{CreateContainer}},
			},
		},
		{
			name: "every step is named for what it works on",
			plan: StartPlan{Agent: worker, Ticket: ticket, Actions: []StartAction{BuildBaseImage, BuildKindImage, CreateContainer, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket}},
			want: StartSteps{
				{Name: "Building ng-base", Actions: []StartAction{BuildBaseImage}},
				{Name: "Building the image of worker", Actions: []StartAction{BuildKindImage}},
				{Name: "Creating ng-ng-7", Actions: []StartAction{CreateContainer}},
				{Name: "Cloning github.com/northgain/cli on its default branch", Actions: []StartAction{CloneRepo}},
				{Name: "Starting alpha with its default model", Actions: []StartAction{StartHarness}},
				{Name: "Waiting for alpha to be ready", Actions: []StartAction{WaitForReady}},
				{Name: "Checking the login of alpha", Actions: []StartAction{CheckLogin}},
				{Name: "Telling github work on ng-7 has begun", Actions: []StartAction{StartTicket}},
			},
		},
		{
			name: "several repos are each cloned on their own default branch",
			plan: StartPlan{Agent: Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: []Repo{{Name: "github.com/northgain/cli"}, {Name: "github.com/northgain/web"}}}, Actions: []StartAction{CloneRepo}},
			want: StartSteps{{Name: "Cloning github.com/northgain/cli, github.com/northgain/web, each on its default branch", Actions: []StartAction{CloneRepo}}},
		},
		{
			name: "setting git names who the agent commits as",
			plan: StartPlan{Agent: worker, GitIdentity: GitIdentity{Name: "Dev", Email: "dev@example.com"}, Actions: []StartAction{SetGitIdentity}},
			want: StartSteps{{Name: "Setting git to commit as Dev <dev@example.com>", Actions: []StartAction{SetGitIdentity}}},
		},
		{
			name: "a harness resumed on a model says the model",
			plan: StartPlan{Agent: Agent{Target: "scratch", Kind: "worker", Harness: "bravo", Model: "sonnet"}, Actions: []StartAction{ResumeHarness}},
			want: StartSteps{{Name: "Resuming bravo, model sonnet", Actions: []StartAction{ResumeHarness}}},
		},
		{name: "a plan with nothing to do has no steps", plan: StartPlan{Agent: worker}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.plan.Steps(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Steps() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestAgentRemoveWarning(t *testing.T) {
	scratch := Agent{Target: "scratch", Kind: "worker"}
	cloning := scratch
	cloning.Repos = []Repo{{Name: "northgain/api", URL: "https://github.com/northgain/api"}}
	lost := LostOf(cloning, []RepoLost{losing(), {Repo: "northgain/web", Unread: "ng could not read the changes in northgain/web", Why: "docker hung"}})
	tests := []struct {
		name    string
		agent   Agent
		running bool
		lost    Lost
		want    []string
	}{
		{
			name:    "a running agent says it runs and how to stop it instead",
			agent:   scratch,
			running: true,
			want: []string{
				"worker scratch is still running.",
				"Removing it deletes its container. You will lose:",
				"  · its conversation",
				"  · any file it made",
				"This cannot be undone.",
				"To pause it and keep everything, run ng stop scratch instead.",
			},
		},
		{
			name:  "a stopped agent has nothing to stop, and one with all its work pushed loses only its conversation",
			agent: cloning,
			want: []string{
				"Removing it deletes its container. You will lose:",
				"  · its conversation",
				"Everything in its repos is committed and pushed.",
				"This cannot be undone.",
			},
		},
		{
			name:  "work in a repo is listed, and one ng could not check says so",
			agent: cloning,
			lost:  lost,
			want: []string{
				"Removing it deletes its container. You will lose:",
				"  · its conversation",
				"  · in northgain/api:",
				"    1 commit not pushed",
				"      def5678 fix the login",
				"    1 stash",
				"      abc1234 WIP on main",
				"    1 file not committed",
				"      ?? notes.md",
				"  · any work in northgain/web it has not pushed",
				"    ng could not read the changes in northgain/web: docker hung",
				"This cannot be undone.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warning := tt.agent.RemoveWarning(tt.running, "run "+scratch.StopCommand(), tt.lost, 40)

			if got, want := warning.Question, "Remove worker scratch?"; got != want {
				t.Errorf("Question = %q, want %q", got, want)
			}
			if !reflect.DeepEqual(warning.Lines, tt.want) {
				t.Errorf("Lines = %q, want %q", warning.Lines, tt.want)
			}
		})
	}
}

func TestLostLines_FitTheRoomAndCountWhatTheyLeaveOut(t *testing.T) {
	repo := losing()
	repo.Files = DiffList{Names: slices.Repeat([]string{"?? notes.md"}, 30), Cut: true}
	lost := LostOf(Agent{}, []RepoLost{repo})
	for _, room := range []int{2, 8, 12, 40} {
		lines := lost.lines(room)

		if len(lines) > room || !strings.Contains(lines[len(lines)-1], "… and ") {
			t.Errorf("lines(%d) = %q, want at most %d that end by saying there is more", room, lines, room)
		}
	}
}

func TestStartSettingsHarnessChoices(t *testing.T) {
	tests := []struct {
		name        string
		settings    StartSettings
		want        []string
		wantDefault string
	}{
		{name: "the default first, then the others as added", settings: StartSettings{DefaultHarness: "bravo", Supported: []string{"alpha", "bravo"}, Added: []string{"alpha", "bravo"}}, want: []string{"bravo", "alpha"}, wantDefault: "bravo"},
		{name: "none ng does not support", settings: StartSettings{Supported: []string{"alpha"}, Added: []string{"retired", "alpha"}}, want: []string{"alpha"}},
		{name: "one added twice once", settings: StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha", "alpha"}}, want: []string{"alpha"}},
		{name: "no default that is not added", settings: StartSettings{DefaultHarness: "bravo", Supported: []string{"alpha", "bravo"}, Added: []string{"alpha"}}, want: []string{"alpha"}},
		{name: "none when none is added", settings: StartSettings{DefaultHarness: "alpha", Supported: []string{"alpha"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, usableDefault := tt.settings.HarnessChoices()
			if !slices.Equal(got, tt.want) || usableDefault != tt.wantDefault {
				t.Errorf("HarnessChoices() = %q, %q, want %q, %q", got, usableDefault, tt.want, tt.wantDefault)
			}
		})
	}
}

func TestStartStepsOf_NumbersEachStepFromOne(t *testing.T) {
	steps := StartPlan{Actions: []StartAction{CreateNetwork, CreateContainer, StartContainer}}.Steps()
	tests := []struct {
		action StartAction
		number int
		found  bool
	}{
		{action: CreateNetwork, number: 1, found: true},
		{action: CreateContainer, number: 1, found: true},
		{action: StartContainer, number: 2, found: true},
		{action: WaitForReady},
	}
	for _, tt := range tests {
		t.Run(string(tt.action), func(t *testing.T) {
			number, step, found := steps.Of(tt.action)

			if number != tt.number || found != tt.found {
				t.Errorf("Of = %d, %t, want %d, %t", number, found, tt.number, tt.found)
			}
			if found && !slices.Contains(step.Actions, tt.action) {
				t.Errorf("Of gave the step %q, which does not hold %s", step.Name, tt.action)
			}
		})
	}
}

func TestAgentAttachRefused_AnAgentStillStartingWaitsForItsStart(t *testing.T) {
	refused := Agent{Target: "scratch", Kind: "worker"}.AttachRefused(AgentStarting)

	if refused == nil || refused.Summary != "worker scratch is still starting" || refused.Fix != "" {
		t.Errorf("AttachRefused = %+v, want that it is still starting, with no fix", refused)
	}
}

func TestAgentSaysToStart_OnlyANotRunningProblemFixedByStartingThisAgent(t *testing.T) {
	scratch := Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		name    string
		problem Diagnostic
		want    bool
	}{
		{name: "it is not running", problem: scratch.NotRunning("worker scratch is stopped", "its container does not run"), want: true},
		{name: "Docker is not running", problem: Diagnostic{Reason: ReasonNotRunning, Fix: "open -a Docker"}},
		{name: "another reason with its start command", problem: Diagnostic{Reason: ReasonCheckFailed, Fix: scratch.StartCommand()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scratch.SaysToStart(tt.problem); got != tt.want {
				t.Errorf("SaysToStart(%+v) = %t, want %t", tt.problem, got, tt.want)
			}
		})
	}
}

func TestAgentSaysToTellAgain_OnlyAProblemTheNextStartOfThisAgentFixes(t *testing.T) {
	scratch := Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		name    string
		problem Diagnostic
		want    bool
	}{
		{name: "the next start tells its tracker", problem: Diagnostic{Reason: ReasonCheckFailed, Fix: scratch.TellAgain()}, want: true},
		{name: "another agent's next start", problem: Diagnostic{Fix: Agent{Target: "other", Kind: "worker"}.TellAgain()}},
		{name: "a fix that only starts it", problem: Diagnostic{Fix: scratch.StartCommand()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scratch.SaysToTellAgain(tt.problem); got != tt.want {
				t.Errorf("SaysToTellAgain(%+v) = %t, want %t", tt.problem, got, tt.want)
			}
		})
	}
}

func TestAgentEndCancelled_SaysTheAgentMayStandAsItWasWithTheCommandThatFinishes(t *testing.T) {
	scratch := Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		ending           EndAction
		wantSummary, fix string
	}{
		{ending: StopContainer, wantSummary: "The stop of worker scratch was cancelled, so it may still run", fix: "ng stop scratch"},
		{ending: RemoveContainer, wantSummary: "The removal of worker scratch was cancelled, so its container may still be there", fix: "ng rm scratch"},
	}
	for _, tt := range tests {
		t.Run(string(tt.ending), func(t *testing.T) {
			got := scratch.EndCancelled(tt.ending)

			if got.Severity != SeverityError || got.Summary != tt.wantSummary || got.Fix != tt.fix {
				t.Errorf("EndCancelled(%s) = %+v, want an error saying %q, fixed by %q", tt.ending, got, tt.wantSummary, tt.fix)
			}
		})
	}
}

func TestAgentEnded(t *testing.T) {
	scratch := Agent{Target: "scratch", Kind: "worker"}
	tests := []struct {
		name    string
		ending  EndAction
		found   bool
		applied []EndAction
		want    string
	}{
		{name: "no container", ending: StopContainer, want: "No agent is named worker scratch, so there is nothing to stop."},
		{name: "nothing to do", ending: StopContainer, found: true, want: "worker scratch is already stopped."},
		{name: "stopped", ending: StopContainer, found: true, applied: []EndAction{StopContainer}, want: "Stopped worker scratch."},
		{name: "removed", ending: RemoveContainer, found: true, applied: []EndAction{RemoveContainer}, want: "Removed worker scratch."},
		{name: "removed and its token revoked", ending: RemoveContainer, found: true, applied: []EndAction{RemoveContainer, RevokeHubToken}, want: "Removed worker scratch and revoked its token for the hub."},
		{name: "an action it does not name", ending: "pause-container", found: true, applied: []EndAction{"pause-container"}, want: "pause-container worker scratch."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scratch.Ended(tt.ending, tt.found, tt.applied); got != tt.want {
				t.Errorf("Ended = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKindChoices(t *testing.T) {
	tests := []struct {
		name  string
		kinds []string
		want  []string
	}{
		{name: "the worker first, then the others in alphabetical order", kinds: []string{"orchestrator", "worker", "griller"}, want: []string{"worker", "griller", "orchestrator"}},
		{name: "the others in alphabetical order when there is no worker", kinds: []string{"orchestrator", "griller"}, want: []string{"griller", "orchestrator"}},
		{name: "none when there are none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := KindChoices(tt.kinds); !slices.Equal(got, tt.want) {
				t.Errorf("KindChoices(%q) = %q, want %q", tt.kinds, got, tt.want)
			}
		})
	}
}

func TestAgent_StartCommand(t *testing.T) {
	tests := []struct {
		name  string
		agent Agent
		want  string
	}{
		{name: "the kind, then the target", agent: Agent{Target: "api-42", Kind: "worker"}, want: "ng start worker api-42"},
		{name: "the target alone when no kind is named", agent: Agent{Target: "api-42"}, want: "ng start api-42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.agent.StartCommand(); got != tt.want {
				t.Errorf("StartCommand() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlanStart_PicksTheKind(t *testing.T) {
	listed := Repo{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}, Repos: []Repo{listed}}
	api := TrackerFile{Tracker: "github-projects", Path: "/config/trackers/github-projects/api.toml", Level: TrackerOnMac, Prefix: "api"}
	defined := TrackerIndex{Winners: map[string]TrackerFile{"api": api}}
	got := TicketDetails{Title: "Fix it", Repo: listed}
	looked := StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: defined, Ticket: &got}}
	withChildren := func(children ...TicketChild) StartSnapshot {
		found := looked
		found.Children, found.ChildrenRead = children, true
		return found
	}
	agent := func(kind string) Agent {
		return Agent{Target: "api-42", Kind: kind, Harness: "alpha", OnTicket: true, Repos: []Repo{listed}, TicketTitle: "Fix it"}
	}
	orchestrator := Agent{Target: "api-42", Kind: OrchestratorKind, Harness: "alpha", OnTicket: true, Repos: []Repo{listed}}
	starts := []StartAction{CreateContainer, SyncHub, StartContainer, SetGitIdentity, CloneRepo, StartHarness, WaitForReady, CheckLogin, StartTicket}
	tests := []struct {
		name         string
		asked        StartRequest
		found        StartSnapshot
		agent        Agent
		readTicket   TicketRead
		readChildren bool
		picked       *KindPick
		want         []StartAction
		refused      *Diagnostic
	}{
		{
			name:       "a new agent on a ticket's shape with no kind asks for its ticket first",
			asked:      StartRequest{Target: "api-42"},
			found:      StartSnapshot{BaseImage: true, Network: true},
			agent:      Agent{Target: "api-42", Harness: "alpha"},
			readTicket: ReadTicketDetails,
		},
		{
			name:         "then asks for its children",
			asked:        StartRequest{Target: "api-42"},
			found:        looked,
			agent:        agent(""),
			readChildren: true,
		},
		{
			name:   "open children make it an orchestrator",
			asked:  StartRequest{Target: "api-42"},
			found:  withChildren(TicketChild{Ticket: "api-43", Open: true, Parent: "api-42"}),
			agent:  agent(OrchestratorKind),
			picked: &KindPick{Ticket: Ticket{Prefix: "api", Number: 42}, Kind: OrchestratorKind, Open: 1},
			want:   starts,
		},
		{
			name:  "a named kind reads no children",
			asked: StartRequest{Target: "api-42", Kind: WorkerKind},
			found: looked,
			agent: agent(WorkerKind),
			want:  starts,
		},
		{
			name:  "an agent the ticket already has starts again whatever its kind, and reads nothing",
			asked: StartRequest{Target: "api-42"},
			found: StartSnapshot{BaseImage: true, Network: true, Container: ContainerStopped, Harness: HarnessWasReady, Existing: orchestrator, TicketStarted: true},
			agent: orchestrator,
			want:  []StartAction{StartContainer, SetGitIdentity, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a name with no kind is refused",
			asked: StartRequest{Target: "notes"},
			refused: &Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable, Summary: "notes is a name, and a name needs its kind", Fix: "ng start <kind> notes",
			},
		},
		{
			name:  "a ticket's shape whose prefix no tracker file defines is a name, so it is refused with no kind",
			asked: StartRequest{Target: "web-1"},
			found: StartSnapshot{BaseImage: true, Network: true, Lookup: &TicketLookup{Prefixes: defined}},
			refused: &Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable, Summary: "web-1 is a name, and a name needs its kind",
				Detail: "no tracker file defines the prefix web", Fix: "ng start <kind> web-1",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.found.GitIdentity = &GitIdentity{Name: "Dev", Email: "dev@example.com"}
			plan := PlanStart(tt.asked, settings, tt.found)

			if !reflect.DeepEqual(plan.Agent, tt.agent) || plan.ReadTicket != tt.readTicket || (plan.ReadChildren != nil) != tt.readChildren ||
				!reflect.DeepEqual(plan.Picked, tt.picked) || !slices.Equal(plan.Actions, tt.want) || !reflect.DeepEqual(plan.Refused, tt.refused) {
				t.Errorf("PlanStart() = %+v,\nwant %+v, read ticket %q, read children %v, picked %+v, actions %v, refused %+v",
					plan, tt.agent, tt.readTicket, tt.readChildren, tt.picked, tt.want, tt.refused)
			}
		})
	}
}
