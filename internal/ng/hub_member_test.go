package ng

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestPlanStart_MakesANewAgentKnownToTheHubAndASecondRunDoesNot(t *testing.T) {
	asked := StartRequest{Target: "scratch", Kind: "worker"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}}
	token := HashToken(NewSecret("a token"))

	first := PlanStart(asked, settings, StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", HubRead: true, HubMembers: &HubMembers{}})

	wantFirst := []StartAction{CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin}
	if !slices.Equal(first.Actions, wantFirst) || first.Agent.Hub != "ng-hub" {
		t.Fatalf("first PlanStart() = %v for hub %q, want %v for ng-hub", first.Actions, first.Agent.Hub, wantFirst)
	}

	made := first.Agent
	made.HubToken = token
	known := HubAgent{Target: "scratch", Role: RoleWorker, TokenHash: token}
	second := PlanStart(asked, settings, StartSnapshot{
		BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady, Existing: made,
		HubRead: true, HubMembers: &HubMembers{Known: []HubAgent{known}, Made: []HubAgent{known}},
	})

	if !slices.Equal(second.Actions, []StartAction{CheckLogin}) || len(second.Warnings) > 0 {
		t.Errorf("second PlanStart() = %v with warnings %v, want only %v", second.Actions, second.Warnings, CheckLogin)
	}
}

func TestPlanStart_HubMembership(t *testing.T) {
	asked := StartRequest{Target: "scratch", Kind: "worker"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}}
	token := HashToken(NewSecret("a token"))
	joined := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Hub: "ng-hub", HubToken: token}
	known := HubAgent{Target: "scratch", Role: RoleWorker, TokenHash: token}
	gone := HubAgent{Target: "gone", Role: RoleWorker, TokenHash: HashToken(NewSecret("another token"))}
	tests := []struct {
		name        string
		found       StartSnapshot
		want        []StartAction
		wantWarning string
		wantFix     string
	}{
		{
			name:  "a new agent is made known once the hub that was down is brought up",
			found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", HubDown: true},
			want:  []StartAction{EnsureHub, CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name:  "a new agent is synced with a hub ng could not read, so it is warned of when the hub cannot be told",
			found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub"},
			want:  []StartAction{CreateContainer, SyncHub, StartContainer, StartHarness, WaitForReady, CheckLogin},
		},
		{
			name: "a running agent the hub does not know is made known",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady, Existing: joined,
				HubRead: true, HubMembers: &HubMembers{Made: []HubAgent{known}},
			},
			want:        []StartAction{SyncHub, CheckLogin},
			wantWarning: "The harness of worker scratch may have started without the hub's tools",
			wantFix:     "ng stop scratch, then ng start worker scratch",
		},
		{
			name: "a running agent the hub was down for is made known once it is brought up",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", HubDown: true, Container: ContainerRunning, Harness: HarnessReady, Existing: joined,
			},
			want:        []StartAction{EnsureHub, SyncHub, CheckLogin},
			wantWarning: "The harness of worker scratch may have started without the hub's tools",
		},
		{
			name: "a stopped agent the hub was down for resumes its harness with the hub there",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", HubDown: true, Container: ContainerStopped, Harness: HarnessReady, Existing: joined,
			},
			want: []StartAction{EnsureHub, SyncHub, StartContainer, ResumeHarness, WaitForReady, CheckLogin},
		},
		{
			name: "an agent whose container is gone is revoked by the next start",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady, Existing: joined,
				HubRead: true, HubMembers: &HubMembers{Known: []HubAgent{known, gone}, Made: []HubAgent{known}},
			},
			want: []StartAction{SyncHub, CheckLogin},
		},
		{
			name: "an agent made before the hub is told it must be made again to join",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady,
				Existing: Agent{Target: "scratch", Kind: "worker", Harness: "alpha"}, HubRead: true, HubMembers: &HubMembers{},
			},
			want:        []StartAction{CheckLogin},
			wantWarning: "worker scratch was made before ng had a hub, so it cannot reach it",
			wantFix:     "ng rm scratch, then ng start worker scratch",
		},
		{
			name: "an agent made for another ng's hub is never made known to this one",
			found: StartSnapshot{
				BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady,
				Existing: Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Hub: "ng-hub-0123456789abcdef", HubToken: token}, HubRead: true, HubMembers: &HubMembers{},
			},
			want:        []StartAction{CheckLogin},
			wantWarning: "worker scratch reaches the hub ng-hub-0123456789abcdef, not this ng's ng-hub",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(asked, settings, tt.found)

			if !slices.Equal(plan.Actions, tt.want) || plan.Refused != nil {
				t.Errorf("PlanStart() = %v, refused %v, want %v", plan.Actions, plan.Refused, tt.want)
			}
			var said, fixes []string
			for _, warning := range plan.Warnings {
				said, fixes = append(said, warning.Summary), append(fixes, warning.Fix)
			}
			if tt.wantWarning == "" && len(said) > 0 || tt.wantWarning != "" && !slices.Contains(said, tt.wantWarning) {
				t.Errorf("PlanStart() warned %q, want %q", said, tt.wantWarning)
			}
			if tt.wantFix != "" && !slices.Contains(fixes, tt.wantFix) {
				t.Errorf("PlanStart() gave the fixes %q, want %q", fixes, tt.wantFix)
			}
		})
	}
}

func TestHubMembers_Plan(t *testing.T) {
	token, other := HashToken(NewSecret("a token")), HashToken(NewSecret("another token"))
	worker := HubAgent{Target: "api-1", Role: RoleWorker, TokenHash: token}
	tests := []struct {
		name      string
		members   HubMembers
		wantJoin  []HubAgent
		wantLeave []HubAgent
	}{
		{name: "an agent the hub knows as it was made changes nothing", members: HubMembers{Known: []HubAgent{worker}, Made: []HubAgent{worker}}},
		{name: "an agent the hub does not know joins", members: HubMembers{Made: []HubAgent{worker}}, wantJoin: []HubAgent{worker}},
		{name: "an agent whose container is gone leaves", members: HubMembers{Known: []HubAgent{worker}}, wantLeave: []HubAgent{worker}},
		{
			name:      "an agent made again with a new token leaves with its old one and joins with its new one",
			members:   HubMembers{Known: []HubAgent{{Target: "api-1", Role: RoleWorker, TokenHash: other}}, Made: []HubAgent{worker}},
			wantJoin:  []HubAgent{worker},
			wantLeave: []HubAgent{{Target: "api-1", Role: RoleWorker, TokenHash: other}},
		},
		{
			name:      "an agent the hub knows in another role is made known in its own",
			members:   HubMembers{Known: []HubAgent{{Target: "api-1", Role: RoleOrchestrator, TokenHash: token}}, Made: []HubAgent{worker}},
			wantJoin:  []HubAgent{worker},
			wantLeave: []HubAgent{{Target: "api-1", Role: RoleOrchestrator, TokenHash: token}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			join, leave := tt.members.Plan()

			if !reflect.DeepEqual(join, tt.wantJoin) || !reflect.DeepEqual(leave, tt.wantLeave) {
				t.Errorf("Plan() = %v, %v, want %v, %v", join, leave, tt.wantJoin, tt.wantLeave)
			}
		})
	}
}

func TestHub_MadeFor(t *testing.T) {
	hub := HubFor("v1.2.3", Image{})
	token := HashToken(NewSecret("a token"))
	containers := []AgentContainer{
		{Name: "ng-api-1", Labels: Agent{Target: "api-1", Kind: "worker", Harness: "alpha", Hub: hub.Container, HubToken: token}.Labels()},
		{Name: "ng-lead", Labels: Agent{Target: "lead", Kind: OrchestratorKind, Harness: "alpha", Hub: hub.Container, HubToken: token}.Labels()},
		{Name: "ng-review", Labels: Agent{Target: "review", Kind: "review", Harness: "alpha", Hub: hub.Container, HubToken: token}.Labels()},
		{Name: "ng-old", Labels: Agent{Target: "old", Kind: "worker", Harness: "alpha"}.Labels()},
		{Name: "ng-qa", Labels: Agent{Target: "qa", Kind: "worker", Harness: "alpha", Hub: "ng-hub-0123456789abcdef", HubToken: token}.Labels()},
		{Name: hub.Container, Labels: hub.Labels()},
	}

	made := hub.MadeFor(containers)

	want := []HubAgent{
		{Target: "api-1", Role: RoleWorker, TokenHash: token},
		{Target: "lead", Role: RoleOrchestrator, TokenHash: token},
		{Target: "review", Role: RoleWorker, TokenHash: token},
	}
	if !reflect.DeepEqual(made, want) {
		t.Errorf("MadeFor() = %v, want %v", made, want)
	}
}

func TestAgentFromLabels_ReadsTheHubItReachesAndItsTokensHash(t *testing.T) {
	token := HashToken(NewSecret("a token"))
	agent := Agent{Target: "api-1", Kind: "worker", Harness: "alpha", Hub: "ng-hub", HubToken: token}
	labels := agent.Labels()

	read, ok := AgentFromLabels(labels)

	if !ok || read.Hub != "ng-hub" || read.HubToken != token {
		t.Fatalf("AgentFromLabels() = %+v, %t, want the hub ng-hub and its token's hash", read, ok)
	}
	if strings.Contains(strings.Join(slices.Collect(maps.Values(labels)), " "), "a token") {
		t.Errorf("Labels() = %v, which holds the token itself", labels)
	}
	labels[labelHubTokenHash] = "not a hash"
	if _, ok := AgentFromLabels(labels); ok {
		t.Errorf("AgentFromLabels() read a token hash that is not one")
	}
}

func TestParseTokenHash(t *testing.T) {
	token := HashToken(NewSecret("a token"))
	tests := []struct {
		name   string
		text   string
		wantOK bool
	}{
		{name: "what String writes", text: token.String(), wantOK: true},
		{name: "upper case", text: strings.ToUpper(token.String())},
		{name: "too short", text: token.String()[2:]},
		{name: "not hex", text: strings.Repeat("z", 64)},
		{name: "empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, ok := ParseTokenHash(tt.text)

			if ok != tt.wantOK || ok && parsed != token {
				t.Errorf("ParseTokenHash(%q) = %v, %t, want ok %t", tt.text, parsed, ok, tt.wantOK)
			}
		})
	}
}

func TestPlanRemove_RevokesOnlyATokenOfThisNgsHub(t *testing.T) {
	token := HashToken(NewSecret("a token"))
	tests := []struct {
		name  string
		agent Agent
		state ContainerState
		want  []EndAction
	}{
		{name: "an agent of this hub", agent: Agent{Target: "scratch", Hub: "ng-hub", HubToken: token}, state: ContainerStopped, want: []EndAction{RemoveContainer, RevokeHubToken}},
		{name: "an agent of another ng's hub", agent: Agent{Target: "scratch", Hub: "ng-hub-0123456789abcdef", HubToken: token}, state: ContainerStopped, want: []EndAction{RemoveContainer}},
		{name: "an agent made before ng had a hub", agent: Agent{Target: "scratch"}, state: ContainerRunning, want: []EndAction{RemoveContainer}},
		{name: "an agent whose container is gone", agent: Agent{Target: "scratch", Hub: "ng-hub", HubToken: token}, state: ContainerMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PlanRemove(tt.agent, tt.state, "ng-hub")

			if !slices.Equal(got, tt.want) || refused != nil {
				t.Errorf("PlanRemove() = %v, %+v, want %v", got, refused, tt.want)
			}
		})
	}
}

func TestPlanStart_AsksWhatTheHubKnowsOnlyForAnAgentAlreadyMadeToReachIt(t *testing.T) {
	asked := StartRequest{Target: "scratch", Kind: "worker"}
	settings := StartSettings{Supported: []string{"alpha"}, DefaultHarness: "alpha", Added: []string{"alpha"}}
	joined := Agent{Target: "scratch", Kind: "worker", Harness: "alpha", Hub: "ng-hub", HubToken: HashToken(NewSecret("a token"))}
	tests := []struct {
		name  string
		found StartSnapshot
		want  bool
	}{
		{name: "an agent made to reach the hub", found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady, Existing: joined}, want: true},
		{name: "a new agent, which is synced whatever the hub knows", found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub"}},
		{name: "an agent made before ng had a hub", found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", Container: ContainerRunning, Harness: HarnessReady, Existing: Agent{Target: "scratch", Kind: "worker", Harness: "alpha"}}},
		{name: "an agent whose hub is down, which is synced once it is up", found: StartSnapshot{BaseImage: true, Network: true, Hub: "ng-hub", HubDown: true, Container: ContainerRunning, Harness: HarnessReady, Existing: joined}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(asked, settings, tt.found)

			if plan.ReadHubMembers != tt.want || tt.want && len(plan.Actions) > 0 {
				t.Errorf("PlanStart() asks for the hub's members %t with actions %v, want %t", plan.ReadHubMembers, plan.Actions, tt.want)
			}
		})
	}
}
