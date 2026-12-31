package ng

import (
	"errors"
	"strings"
	"testing"
)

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

func TestCheckHubText_RefusesEmptyTextAndTextOverTheLimit(t *testing.T) {
	tests := []struct {
		name string
		text string
		want error
	}{
		{name: "no text", text: "", want: ErrEmptyText},
		{name: "only spaces and line ends", text: " \t\n ", want: ErrEmptyText},
		{name: "one word", text: "Done."},
		{name: "exactly the limit", text: strings.Repeat("a", MostHubText)},
		{name: "one byte over the limit", text: strings.Repeat("a", MostHubText+1), want: ErrTextTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckHubText(tt.text); !errors.Is(err, tt.want) {
				t.Errorf("CheckHubText = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestFitsInbox_TakesTheFirstAlwaysThenOnlyWhatFits(t *testing.T) {
	tests := []struct {
		name        string
		sofar, next int
		want        bool
	}{
		{name: "the first, however long", sofar: 0, next: MostInboxText + 1, want: true},
		{name: "one that fills it exactly", sofar: MostInboxText / 2, next: MostInboxText / 2, want: true},
		{name: "one a byte past it", sofar: MostInboxText / 2, next: MostInboxText/2 + 1, want: false},
		{name: "any after a full one", sofar: MostInboxText, next: 1, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FitsInbox(tt.sofar, tt.next); got != tt.want {
				t.Errorf("FitsInbox(%d, %d) = %t, want %t", tt.sofar, tt.next, got, tt.want)
			}
		})
	}
}
