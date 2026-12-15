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
		{name: "a score below the range has no time left", score: -3, want: 0},
		{name: "a score above the range lasts the maximum", score: 14, want: 730},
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

func rankDay(year int, month time.Month, dayOfMonth int) time.Time {
	return time.Date(year, month, dayOfMonth, 0, 0, 0, 0, time.UTC)
}

func TestExpired(t *testing.T) {
	checked := rankDay(2026, time.January, 1)
	tests := []struct {
		name  string
		score int
		today time.Time
		want  bool
	}{
		{name: "a card at 0 is expired the day it was checked", score: 0, today: checked, want: true},
		{name: "a live card is not expired the day it was checked", score: 1, today: checked, want: false},
		{name: "a card is not expired the day before its lifetime ends", score: 1, today: rankDay(2026, time.March, 31), want: false},
		{name: "a card is not expired the day its lifetime ends", score: 1, today: rankDay(2026, time.April, 1), want: false},
		{name: "a card is expired the day after its lifetime ends", score: 1, today: rankDay(2026, time.April, 2), want: true},
		{name: "a higher score outlives a lower one", score: 10, today: rankDay(2026, time.April, 2), want: false},
		{name: "the highest score is expired the day after two years", score: 10, today: rankDay(2028, time.January, 2), want: true},
		{name: "a score below the range is expired the day it was checked", score: -3, today: checked, want: true},
		{name: "a score above the range lives as long as the highest", score: 14, today: rankDay(2028, time.January, 1), want: false},
		{name: "a score above the range is expired the day after two years", score: 14, today: rankDay(2028, time.January, 2), want: true},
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

func TestExpired_CountsCalendarDays(t *testing.T) {
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("load time zone: %v", err)
	}
	west := time.FixedZone("west", -7*60*60)
	tests := []struct {
		name    string
		checked time.Time
		today   time.Time
		want    bool
	}{
		{
			name:    "late on the checked day to early on the day after the last is expired",
			checked: time.Date(2026, time.January, 1, 23, 0, 0, 0, time.UTC),
			today:   time.Date(2026, time.April, 2, 1, 0, 0, 0, time.UTC),
			want:    true,
		},
		{
			name:    "an evening on the last day is read in its own zone",
			checked: rankDay(2026, time.January, 1),
			today:   time.Date(2026, time.April, 1, 20, 0, 0, 0, west),
			want:    false,
		},
		{
			name:    "a clock change in between does not add a day of life",
			checked: time.Date(2026, time.January, 1, 0, 0, 0, 0, pacific),
			today:   time.Date(2026, time.April, 2, 0, 0, 0, 0, pacific),
			want:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Expired(1, tt.checked, tt.today, DefaultFade())

			if got != tt.want {
				t.Errorf("Expired(1, %s, %s, DefaultFade()) = %t, want %t", tt.checked.Format(time.RFC3339), tt.today.Format(time.RFC3339), got, tt.want)
			}
		})
	}
}

func TestRateUp(t *testing.T) {
	tests := []struct {
		name  string
		score int
		want  int
	}{
		{name: "a rating up adds one", score: 5, want: 6},
		{name: "a card at 0 can be rated back up", score: 0, want: 1},
		{name: "a card at 10 stays at 10", score: 10, want: 10},
		{name: "a score below the range comes back into it", score: -3, want: 0},
		{name: "a score above the range comes back into it", score: 14, want: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RateUp(tt.score)

			if got != tt.want {
				t.Errorf("RateUp(%d) = %d, want %d", tt.score, got, tt.want)
			}
		})
	}
}

func TestRateDown(t *testing.T) {
	tests := []struct {
		name  string
		score int
		want  int
	}{
		{name: "a rating down takes one", score: 5, want: 4},
		{name: "a card at 1 drops to 0", score: 1, want: 0},
		{name: "a card at 0 stays at 0", score: 0, want: 0},
		{name: "a score below the range comes back into it", score: -3, want: 0},
		{name: "a score above the range comes back into it", score: 14, want: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RateDown(tt.score)

			if got != tt.want {
				t.Errorf("RateDown(%d) = %d, want %d", tt.score, got, tt.want)
			}
		})
	}
}

func TestWeight_HigherScoreWeighsMore(t *testing.T) {
	today := rankDay(2026, time.June, 1)
	checkedDays := []struct {
		name    string
		checked time.Time
	}{
		{name: "checked today", checked: today},
		{name: "checked a month ago", checked: rankDay(2026, time.May, 1)},
	}
	for _, tt := range checkedDays {
		t.Run(tt.name, func(t *testing.T) {
			for lower := 0; lower < 10; lower++ {
				for higher := lower + 1; higher <= 10; higher++ {
					low := Weight(lower, tt.checked, today, DefaultFade())
					high := Weight(higher, tt.checked, today, DefaultFade())

					if high <= low {
						t.Errorf("Weight at score %d = %v, want more than %v at score %d", higher, high, low, lower)
					}
				}
			}
		})
	}
}

func TestWeight_LaterCheckedWeighsMore(t *testing.T) {
	today := rankDay(2026, time.June, 1)
	for score := 1; score <= 10; score++ {
		earlier := Weight(score, rankDay(2026, time.April, 1), today, DefaultFade())
		later := Weight(score, rankDay(2026, time.April, 2), today, DefaultFade())

		if later <= earlier {
			t.Errorf("Weight at score %d checked a day later = %v, want more than %v", score, later, earlier)
		}
	}
}

func TestWeight_ExpiredWeighsLessThanAnyLiveCard(t *testing.T) {
	today := rankDay(2026, time.June, 1)
	lastLiveDay := rankDay(2026, time.March, 3)
	weakestLive := Weight(1, lastLiveDay, today, DefaultFade())
	tests := []struct {
		name    string
		score   int
		checked time.Time
	}{
		{name: "a card at 0 checked today", score: 0, checked: today},
		{name: "the lowest score a day past its lifetime", score: 1, checked: rankDay(2026, time.March, 2)},
		{name: "the highest score a day past its lifetime", score: 10, checked: rankDay(2024, time.May, 31)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Weight(tt.score, tt.checked, today, DefaultFade())

			if got >= weakestLive {
				t.Errorf("Weight(%d, %s) = %v, want less than %v, the weakest live card", tt.score, tt.checked.Format(time.DateOnly), got, weakestLive)
			}
		})
	}
}

func TestWeight(t *testing.T) {
	today := rankDay(2026, time.June, 1)
	tests := []struct {
		name    string
		score   int
		checked time.Time
		fade    Fade
		want    float64
	}{
		{name: "a new card checked today", score: 5, checked: today, fade: DefaultFade(), want: 2.5},
		{name: "the best card checked today", score: 10, checked: today, fade: DefaultFade(), want: 3},
		{name: "the lowest score on its last day", score: 1, checked: rankDay(2026, time.March, 3), fade: DefaultFade(), want: 1.1},
		{name: "a checked date in the future counts as today", score: 5, checked: rankDay(2026, time.July, 1), fade: DefaultFade(), want: 2.5},
		{name: "a fade of no days leaves only the score", score: 5, checked: today, fade: Fade{}, want: 1.5},
		{name: "an expired card", score: 5, checked: rankDay(2024, time.June, 1), fade: DefaultFade(), want: 0},
		{name: "a score below the range weighs nothing", score: -3, checked: today, fade: DefaultFade(), want: 0},
		{name: "a score above the range weighs as the best card", score: 14, checked: today, fade: DefaultFade(), want: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Weight(tt.score, tt.checked, today, tt.fade)

			if got != tt.want {
				t.Errorf("Weight(%d, %s, %+v) = %v, want %v", tt.score, tt.checked.Format(time.DateOnly), tt.fade, got, tt.want)
			}
		})
	}
}
