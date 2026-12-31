package ng

import (
	"testing"
	"time"
)

func TestReadRouteOf_ReadsARunningAgentInItselfAndAStoppedOneInAReader(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker"}
	tests := []struct {
		name        string
		state       ContainerState
		want        ReadRoute
		wantRefused bool
		wantFix     string
	}{
		{name: "running", state: ContainerRunning, want: ReadInAgent},
		{name: "stopped", state: ContainerStopped, want: ReadInReader},
		{name: "paused", state: ContainerPaused, wantRefused: true, wantFix: "docker container unpause ng-api-42"},
		{name: "restarting", state: ContainerRestarting, wantRefused: true, wantFix: "wait for Docker to finish starting it, then run this again"},
		{name: "dead", state: ContainerDead, wantRefused: true, wantFix: "ng rm api-42"},
		{name: "a state Docker is moving through", state: "removing", wantRefused: true, wantFix: "wait for Docker to finish with it, then run this again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := ReadRouteOf(agent, tt.state)

			if (refused != nil) != tt.wantRefused {
				t.Fatalf("ReadRouteOf(%q) refused = %+v, want refused %t", tt.state, refused, tt.wantRefused)
			}
			if refused == nil && got != tt.want {
				t.Errorf("ReadRouteOf(%q) = %v, want %v", tt.state, got, tt.want)
			}
			if refused != nil && refused.Fix != tt.wantFix {
				t.Errorf("fix = %q, want %q", refused.Fix, tt.wantFix)
			}
			if refused != nil && refused.Summary != "worker api-42 cannot be read while its container is "+string(tt.state) {
				t.Errorf("refusal = %q", refused.Summary)
			}
		})
	}
}

func TestReaderContainer_CannotBeAnAgentsContainer(t *testing.T) {
	got := Agent{Target: "api"}.ReaderContainer("0a1b2c3d")

	if got != "ng-api_read-0a1b2c3d" {
		t.Errorf("ReaderContainer = %q, want ng-api_read-0a1b2c3d", got)
	}
	// No agent's target holds an underscore, so no agent's container can take the reader's name.
	if IsAgentTarget("api_read-0a1b2c3d") {
		t.Error("a reader's name is an agent's target too")
	}
}

func TestReaderLabels_TieTheReaderToItsAgentAndNotToTheAgentList(t *testing.T) {
	labels := Agent{Target: "api"}.ReaderLabels()

	if labels[labelReaderOf] != "api" {
		t.Errorf("labels = %v, want %s=api", labels, labelReaderOf)
	}
	for name := range ImageLabels() {
		if _, found := labels[name]; found {
			t.Errorf("labels = %v, want none that ng ls lists as an agent's", labels)
		}
	}
}

func TestReaderStale_OnlyOnceNoReadCouldStillUseIt(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		created time.Time
		want    bool
	}{
		{name: "just made", created: now, want: false},
		{name: "as old as the longest read", created: now.Add(-mostReaderAge), want: false},
		{name: "older than the longest read", created: now.Add(-mostReaderAge - time.Second), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReaderStale(tt.created, now); got != tt.want {
				t.Errorf("ReaderStale = %t, want %t", got, tt.want)
			}
		})
	}
}
