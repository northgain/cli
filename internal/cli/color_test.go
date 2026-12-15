package cli

import "testing"

func TestWantsColor(t *testing.T) {
	tests := []struct {
		name       string
		noColor    string
		term       string
		isTerminal bool
		want       bool
	}{
		{name: "a terminal gets colour", term: "xterm-256color", isTerminal: true, want: true},
		{name: "a pipe gets none", term: "xterm-256color", isTerminal: false, want: false},
		{name: "NO_COLOR turns it off", noColor: "1", term: "xterm-256color", isTerminal: true, want: false},
		{name: "a dumb terminal gets none", term: "dumb", isTerminal: true, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WantsColor(tt.noColor, tt.term, tt.isTerminal)

			if got != tt.want {
				t.Errorf("WantsColor(%q, %q, %t) = %t, want %t", tt.noColor, tt.term, tt.isTerminal, got, tt.want)
			}
		})
	}
}
