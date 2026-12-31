package ng

import "testing"

func TestInWords_JoinsAsASentenceDoes(t *testing.T) {
	tests := []struct {
		name  string
		items []string
		want  string
	}{
		{name: "none", want: ""},
		{name: "one", items: []string{"a"}, want: "a"},
		{name: "two", items: []string{"a", "b"}, want: "a and b"},
		{name: "three", items: []string{"a", "b", "c"}, want: "a, b and c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InWords(tt.items); got != tt.want {
				t.Errorf("InWords(%q) = %q, want %q", tt.items, got, tt.want)
			}
		})
	}
}
