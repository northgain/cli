package ng

import "testing"

func TestHubRole_Known(t *testing.T) {
	tests := []struct {
		role HubRole
		want bool
	}{
		{role: RoleWorker, want: true},
		{role: RoleOrchestrator, want: true},
		{role: "review", want: false},
		{role: "", want: false},
	}
	for _, tt := range tests {
		t.Run(string(tt.role), func(t *testing.T) {
			if got := tt.role.Known(); got != tt.want {
				t.Errorf("%q.Known() = %t, want %t", tt.role, got, tt.want)
			}
		})
	}
}

func TestHubAction_Known(t *testing.T) {
	tests := []struct {
		action RequestAction
		want   bool
	}{
		{action: RequestStart, want: true},
		{action: RequestStop, want: true},
		{action: RequestRestart, want: true},
		{action: RequestRemove, want: true},
		{action: "rebuild", want: false},
		{action: "", want: false},
	}
	for _, tt := range tests {
		t.Run(string(tt.action), func(t *testing.T) {
			if got := tt.action.Known(); got != tt.want {
				t.Errorf("%q.Known() = %t, want %t", tt.action, got, tt.want)
			}
		})
	}
}

func TestRoleOf_GivesAnyKindButAnOrchestratorAWorkersRole(t *testing.T) {
	tests := []struct {
		kind string
		want HubRole
	}{
		{kind: "orchestrator", want: RoleOrchestrator},
		{kind: "worker", want: RoleWorker},
		{kind: "review", want: RoleWorker},
		{kind: "Orchestrator", want: RoleWorker},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			if got := RoleOf(tt.kind); got != tt.want {
				t.Errorf("RoleOf(%q) = %q, want %q", tt.kind, got, tt.want)
			}
		})
	}
}
