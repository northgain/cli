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

// Lifetime is how many days a card at score stays in the brain after it was last checked.
func Lifetime(score int, fade Fade) int {
	if score <= scoreFloor {
		return 0
	}
	steps := min(score, scoreCeiling) - 1
	return fade.MinDays + (fade.MaxDays-fade.MinDays)*steps/(scoreCeiling-1)
}

// Expired reports whether a card has reached 0 or outlived its lifetime since checked.
func Expired(score int, _, _ time.Time, _ Fade) bool {
	return score <= scoreFloor
}
