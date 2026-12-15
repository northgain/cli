package ng

import "testing"

func TestLifetime(t *testing.T) {
	tests := []struct {
		name  string
		score int
		want  int
	}{
		{name: "a card at 0 has no time left", score: 0, want: 0},
		{name: "the lowest live score lasts the minimum", score: 1, want: 90},
		{name: "a new card sits on the line between", score: 5, want: 374},
		{name: "the highest score lasts the maximum", score: 10, want: 730},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Lifetime(tt.score, DefaultFade())

			if got != tt.want {
				t.Errorf("Lifetime(%d, DefaultFade()) = %d, want %d", tt.score, got, tt.want)
			}
		})
	}
}
