package ng

import (
	"testing"
	"time"
)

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

func day(year int, month time.Month, dayOfMonth int) time.Time {
	return time.Date(year, month, dayOfMonth, 0, 0, 0, 0, time.UTC)
}

func TestExpired(t *testing.T) {
	checked := day(2026, time.January, 1)
	tests := []struct {
		name  string
		score int
		today time.Time
		want  bool
	}{
		{name: "a card at 0 is expired the day it was checked", score: 0, today: checked, want: true},
		{name: "a live card is not expired the day it was checked", score: 1, today: checked, want: false},
		{name: "a card is not expired the day before its lifetime ends", score: 1, today: day(2026, time.March, 31), want: false},
		{name: "a card is not expired the day its lifetime ends", score: 1, today: day(2026, time.April, 1), want: false},
		{name: "a card is expired the day after its lifetime ends", score: 1, today: day(2026, time.April, 2), want: true},
		{name: "the time of day does not end a lifetime early", score: 1, today: time.Date(2026, time.April, 1, 23, 59, 0, 0, time.UTC), want: false},
		{name: "a higher score outlives a lower one", score: 10, today: day(2026, time.April, 2), want: false},
		{name: "the highest score is expired the day after two years", score: 10, today: day(2028, time.January, 2), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Expired(tt.score, checked, tt.today, DefaultFade())

			if got != tt.want {
				t.Errorf("Expired(%d, %s, %s, DefaultFade()) = %t, want %t", tt.score, checked.Format(time.DateOnly), tt.today.Format(time.DateOnly), got, tt.want)
			}
		})
	}
}
