// Package ng holds the pure types and rules of the ng CLI.
package ng

import "time"

const (
	scoreFloor   = 0
	scoreCeiling = 10
)

// Fade is how many days a card lives unconfirmed, at the lowest live score and at the highest.
type Fade struct {
	MinDays int
	MaxDays int
}

// DefaultFade is the fade used when the config sets none.
func DefaultFade() Fade {
	return Fade{MinDays: 90, MaxDays: 730}
}

// RateUp is the score after a card helped.
func RateUp(score int) int {
	return clampScore(score + 1)
}

// RateDown is the score after a card did not help.
func RateDown(score int) int {
	return clampScore(score - 1)
}

func clampScore(score int) int {
	return max(scoreFloor, min(score, scoreCeiling))
}

// Lifetime is how many days a card at score stays in the brain after it was last checked.
func Lifetime(score int, fade Fade) int {
	score = clampScore(score)
	if score == scoreFloor {
		return 0
	}
	return fade.MinDays + (fade.MaxDays-fade.MinDays)*(score-1)/(scoreCeiling-1)
}

// Expired reports whether a card has reached 0 or outlived its lifetime since checked.
// Each time is read as a date in its own zone, so today is the user's local time.
func Expired(score int, checked, today time.Time, fade Fade) bool {
	return score <= scoreFloor || daysBetween(checked, today) > Lifetime(score, fade)
}

// Weight is what a text match is multiplied by: 0 for an expired card, more than 1 for any other.
// A live card gains up to 1 for its score and up to 1 for how much of its lifetime is left.
func Weight(score int, checked, today time.Time, fade Fade) float64 {
	if Expired(score, checked, today, fade) {
		return 0
	}
	return 1 + float64(clampScore(score))/scoreCeiling + lifetimeShareLeft(score, checked, today, fade)
}

func lifetimeShareLeft(score int, checked, today time.Time, fade Fade) float64 {
	lifetime := Lifetime(score, fade)
	if lifetime <= 0 {
		return 0
	}
	// A checked date in the future counts as today, so it cannot weigh more than a card checked today.
	age := max(0, daysBetween(checked, today))
	return 1 - float64(age)/float64(lifetime)
}

// daysBetween counts calendar days, so the time of day and a clock change never shift a card's age.
func daysBetween(from, to time.Time) int {
	return int(calendarDay(to).Sub(calendarDay(from)) / (24 * time.Hour))
}

func calendarDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
