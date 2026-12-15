package ng

import (
	"reflect"
	"testing"
	"time"
)

const validCard = `---
type: error-fix
repos: [cli, monorepo]
paths: [internal/cli, scripts/check.sh]
created: 2026-12-01
checked: 2026-12-15
score: 7
---

# The linter is missing after a fresh clone

Run mise install first.

The linter is pinned in mise.toml.
`

func day(year int, month time.Month, dayOfMonth int) time.Time {
	return time.Date(year, month, dayOfMonth, 0, 0, 0, 0, time.UTC)
}

func TestParseCard_ValidCardGivesEveryField(t *testing.T) {
	got, err := ParseCard("cards/linter-missing.md", []byte(validCard))
	if err != nil {
		t.Fatalf("ParseCard: %v", err)
	}

	want := Card{
		Path:    "cards/linter-missing.md",
		Type:    CardErrorFix,
		Repos:   []string{"cli", "monorepo"},
		Paths:   []string{"internal/cli", "scripts/check.sh"},
		Created: day(2026, time.December, 1),
		Checked: day(2026, time.December, 15),
		Score:   7,
		Title:   "The linter is missing after a fresh clone",
		Body:    "Run mise install first.\n\nThe linter is pinned in mise.toml.",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("card = %+v, want %+v", got, want)
	}
}
