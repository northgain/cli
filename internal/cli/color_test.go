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
		{name: "a terminal gets color", term: "xterm-256color", isTerminal: true, want: true},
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

func TestShowsFullColor(t *testing.T) {
	tests := []struct {
		name      string
		colorTerm string
		want      bool
	}{
		{name: "truecolor says so", colorTerm: "truecolor", want: true},
		{name: "24bit says so", colorTerm: "24bit", want: true},
		{name: "nothing set says 256 colours", colorTerm: "", want: false},
		{name: "any other word says 256 colours", colorTerm: "yes", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ShowsFullColor(tt.colorTerm)

			if got != tt.want {
				t.Errorf("ShowsFullColor(%q) = %t, want %t", tt.colorTerm, got, tt.want)
			}
		})
	}
}
