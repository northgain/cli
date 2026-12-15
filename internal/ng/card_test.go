package ng

import (
	"errors"
	"reflect"
	"strings"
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

func TestParseCard_RefusesBrokenCard(t *testing.T) {
	tests := []struct {
		name  string
		old   string
		new   string
		field string
		value string
	}{
		{name: "an unknown type", old: "type: error-fix", new: "type: decision", field: "type", value: "decision"},
		{name: "no type", old: "type: error-fix\n", new: "", field: "type", value: ""},
		{name: "no repos", old: "repos: [cli, monorepo]\n", new: "", field: "repos", value: ""},
		{name: "an empty repos list", old: "repos: [cli, monorepo]", new: "repos: []", field: "repos", value: "[]"},
		{name: "repos that is not a list", old: "repos: [cli, monorepo]", new: "repos: cli", field: "repos", value: "cli"},
		{name: "a list that is never closed", old: "repos: [cli, monorepo]", new: "repos: [cli", field: "repos", value: "[cli"},
		{name: "an empty item in repos", old: "repos: [cli, monorepo]", new: "repos: [cli, ]", field: "repos", value: "[cli, ]"},
		{name: "a repo that is not a name", old: "repos: [cli, monorepo]", new: "repos: [cli, mono repo]", field: "repos", value: "mono repo"},
		{name: "a repo that reads as a flag", old: "repos: [cli, monorepo]", new: "repos: [-cli]", field: "repos", value: "-cli"},
		{name: "paths that is not a list", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: internal/cli", field: "paths", value: "internal/cli"},
		{name: "a path from the root of the disk", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: [/etc/hosts]", field: "paths", value: "/etc/hosts"},
		{name: "a path that climbs out of the repo", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: [internal/../../monorepo]", field: "paths", value: "internal/../../monorepo"},
		{name: "a path holding a bracket", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: [[internal/cli]]", field: "paths", value: "[internal/cli]"},
		{name: "no created", old: "created: 2026-12-01\n", new: "", field: "created", value: ""},
		{name: "created that is not a day", old: "created: 2026-12-01", new: "created: yesterday", field: "created", value: "yesterday"},
		{name: "created without leading zeros", old: "created: 2026-12-01", new: "created: 2026-12-1", field: "created", value: "2026-12-1"},
		{name: "no checked", old: "checked: 2026-12-15\n", new: "", field: "checked", value: ""},
		{name: "checked on a day that does not exist", old: "checked: 2026-12-15", new: "checked: 2026-12-32", field: "checked", value: "2026-12-32"},
		{name: "checked before created", old: "checked: 2026-12-15", new: "checked: 2026-11-30", field: "checked", value: "2026-11-30"},
		{name: "no score", old: "score: 7\n", new: "", field: "score", value: ""},
		{name: "a score above 10", old: "score: 7", new: "score: 11", field: "score", value: "11"},
		{name: "a score below 0", old: "score: 7", new: "score: -1", field: "score", value: "-1"},
		{name: "a score with a fraction", old: "score: 7", new: "score: 7.5", field: "score", value: "7.5"},
		{name: "a score in words", old: "score: 7", new: "score: high", field: "score", value: "high"},
		{name: "a score with a leading zero", old: "score: 7", new: "score: 07", field: "score", value: "07"},
		{name: "a field given twice", old: "score: 7", new: "score: 7\nscore: 8", field: "score", value: "8"},
		{name: "an unknown field", old: "score: 7", new: "score: 7\nauthor: nick", field: "author", value: "nick"},
		{name: "a field in capitals", old: "score: 7", new: "Score: 7", field: "Score", value: "7"},
		{name: "a frontmatter line that is not key: value", old: "score: 7", new: "score 7", field: "frontmatter", value: "score 7"},
		{name: "no opening fence", old: "---\ntype", new: "type", field: "frontmatter", value: "type: error-fix"},
		{name: "no closing fence", old: "score: 7\n---\n", new: "score: 7\n", field: "frontmatter", value: ""},
		{name: "Windows line endings", old: "---\ntype", new: "---\r\ntype", field: "frontmatter", value: "---\r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(validCard, tt.old) {
				t.Fatalf("the valid card does not hold %q", tt.old)
			}
			broken := strings.Replace(validCard, tt.old, tt.new, 1)

			_, err := ParseCard("cards/linter-missing.md", []byte(broken))

			var got CardError
			if !errors.As(err, &got) {
				t.Fatalf("error = %v, want a CardError", err)
			}
			if got.Path != "cards/linter-missing.md" || got.Field != tt.field || got.Value != tt.value {
				t.Errorf("error names %q, field %q, value %q; want field %q, value %q", got.Path, got.Field, got.Value, tt.field, tt.value)
			}
		})
	}
}

func TestParseCard_AcceptsEachLimit(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
	}{
		{name: "no paths line", old: "paths: [internal/cli, scripts/check.sh]\n", new: ""},
		{name: "an empty paths list", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: []"},
		{name: "a score of 0", old: "score: 7", new: "score: 0"},
		{name: "a score of 10", old: "score: 7", new: "score: 10"},
		{name: "checked on the day it was created", old: "checked: 2026-12-15", new: "checked: 2026-12-01"},
		{name: "one repo", old: "repos: [cli, monorepo]", new: "repos: [cli]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(validCard, tt.old) {
				t.Fatalf("the valid card does not hold %q", tt.old)
			}
			edited := strings.Replace(validCard, tt.old, tt.new, 1)

			if _, err := ParseCard("cards/linter-missing.md", []byte(edited)); err != nil {
				t.Errorf("ParseCard: %v", err)
			}
		})
	}
}

func TestCardError_NamesFileFieldAndValue(t *testing.T) {
	_, err := ParseCard("cards/linter-missing.md", []byte(strings.Replace(validCard, "score: 7", "score: 11", 1)))

	want := `cards/linter-missing.md: score "11" must be from 0 to 10`
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
}
