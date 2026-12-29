package ng

import "testing"

func TestShellWord(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "a plain path is left as it is", text: "/usr/local/bin/ng", want: "/usr/local/bin/ng"},
		{name: "a space is quoted", text: "/Users/dev/My Files/brain", want: "'/Users/dev/My Files/brain'"},
		{name: "a quote inside is closed, escaped and reopened", text: "it's", want: `'it'\''s'`},
		{name: "a dollar is quoted so it is not expanded", text: "$HOME", want: "'$HOME'"},
		{name: "empty is a word of its own", text: "", want: "''"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShellWord(tt.text); got != tt.want {
				t.Errorf("ShellWord(%q) = %s, want %s", tt.text, got, tt.want)
			}
		})
	}
}
