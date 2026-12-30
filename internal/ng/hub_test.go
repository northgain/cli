package ng

import "testing"

func TestHubAction_Known(t *testing.T) {
	tests := []struct {
		action HubAction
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
