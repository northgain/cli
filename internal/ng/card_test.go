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

func editValidCard(t *testing.T, old, replacement string) string {
	t.Helper()
	if !strings.Contains(validCard, old) {
		t.Fatalf("the valid card does not hold %q", old)
	}
	return strings.Replace(validCard, old, replacement, 1)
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
		{name: "a path that reads as a flag", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: [--output=x]", field: "paths", value: "--output=x"},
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
		{name: "an unknown field", old: "score: 7", new: "score: 7\nauthor: nick", field: "frontmatter", value: "author: nick"},
		{name: "a field in capitals", old: "score: 7", new: "Score: 7", field: "frontmatter", value: "Score: 7"},
		{name: "a frontmatter line that is not key: value", old: "score: 7", new: "score 7", field: "frontmatter", value: "score 7"},
		{name: "no opening fence", old: "---\ntype", new: "type", field: "frontmatter", value: "type: error-fix"},
		{name: "no closing fence", old: "score: 7\n---\n", new: "score: 7\n", field: "frontmatter", value: ""},
		{name: "Windows line endings", old: "---\ntype", new: "---\r\ntype", field: "frontmatter", value: "---\r"},
		{name: "no title", old: "# The linter is missing after a fresh clone\n\n", new: "", field: "title", value: "Run mise install first."},
		{name: "a heading with no words", old: "# The linter is missing after a fresh clone", new: "# ", field: "title", value: ""},
		{name: "a second-level heading as the title", old: "# The linter", new: "## The linter", field: "title", value: "## The linter is missing after a fresh clone"},
		{name: "text before the title", old: "---\n\n# The", new: "---\n\nSee below.\n\n# The", field: "title", value: "See below."},
		{name: "a title holding a terminal escape", old: "# The linter", new: "# The \x1b[2Jlinter", field: "title", value: "The \x1b[2Jlinter is missing after a fresh clone"},
		{name: "nothing after the frontmatter", old: "---\n\n# The linter is missing after a fresh clone\n\nRun mise install first.\n\nThe linter is pinned in mise.toml.\n", new: "---\n", field: "title", value: ""},
		{name: "no body", old: "\nRun mise install first.\n\nThe linter is pinned in mise.toml.\n", new: "", field: "body", value: ""},
		{name: "a body holding a terminal escape", old: "Run mise install first.", new: "Run \x1b[2Jmise install first.", field: "body", value: "Run \x1b[2Jmise install first."},
		{name: "a body holding a carriage return", old: "The linter is pinned", new: "The linter\ris pinned", field: "body", value: "The linter\ris pinned in mise.toml."},
		{name: "a body of blank lines", old: "Run mise install first.\n\nThe linter is pinned in mise.toml.", new: " \n\t", field: "body", value: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			broken := editValidCard(t, tt.old, tt.new)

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
		{name: "a paths line with no value", old: "paths: [internal/cli, scripts/check.sh]", new: "paths:"},
		{name: "an empty paths list", old: "paths: [internal/cli, scripts/check.sh]", new: "paths: []"},
		{name: "a body holding a tab", old: "Run mise install first.", new: "\tmise install"},
		{name: "a score of 0", old: "score: 7", new: "score: 0"},
		{name: "a score of 10", old: "score: 7", new: "score: 10"},
		{name: "checked on the day it was created", old: "checked: 2026-12-15", new: "checked: 2026-12-01"},
		{name: "one repo", old: "repos: [cli, monorepo]", new: "repos: [cli]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edited := editValidCard(t, tt.old, tt.new)

			if _, err := ParseCard("cards/linter-missing.md", []byte(edited)); err != nil {
				t.Errorf("ParseCard: %v", err)
			}
		})
	}
}

func TestCardError_NamesFileFieldAndValue(t *testing.T) {
	_, err := ParseCard("cards/linter-missing.md", []byte(editValidCard(t, "score: 7", "score: 11")))

	want := `cards/linter-missing.md: score "11" must be from 0 to 10`
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
}

func TestParseCard_KeepsTheIndentOfTheBody(t *testing.T) {
	indented := editValidCard(t, "Run mise install first.", "    mise install")

	got, err := ParseCard("cards/linter-missing.md", []byte(indented))
	if err != nil {
		t.Fatalf("ParseCard: %v", err)
	}

	want := "    mise install\n\nThe linter is pinned in mise.toml."
	if got.Body != want {
		t.Errorf("body = %q, want %q", got.Body, want)
	}
}

func TestNewCard_StartsAtFiveOnTheGivenDay(t *testing.T) {
	lateEvening := time.Date(2026, time.December, 15, 23, 30, 0, 0, time.FixedZone("PST", -8*60*60))

	got, err := NewCard(CardDraft{
		Type:  CardGotcha,
		Repos: []string{"cli"},
		Paths: []string{"scripts/check.sh"},
		Title: "  The linter is missing  ",
		Body:  "\nRun mise install first.\n",
	}, lateEvening)
	if err != nil {
		t.Fatalf("NewCard: %v", err)
	}

	want := Card{
		Path:    "cards/the-linter-is-missing.md",
		Type:    CardGotcha,
		Repos:   []string{"cli"},
		Paths:   []string{"scripts/check.sh"},
		Created: day(2026, time.December, 15),
		Checked: day(2026, time.December, 15),
		Score:   5,
		Title:   "The linter is missing",
		Body:    "Run mise install first.",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("card = %+v, want %+v", got, want)
	}
}

func TestNewCard_RefusesBrokenDraft(t *testing.T) {
	tests := []struct {
		name  string
		draft CardDraft
		path  string
		field string
		value string
	}{
		{name: "no repos", draft: CardDraft{Type: CardGotcha, Title: "The linter is missing", Body: "Run mise install first."}, path: "cards/the-linter-is-missing.md", field: "repos", value: "[]"},
		{name: "a title with nothing to slug", draft: CardDraft{Type: CardGotcha, Repos: []string{"cli"}, Title: "???", Body: "Run mise install first."}, path: "cards/.md", field: "title", value: "???"},
		{name: "a title of two lines", draft: CardDraft{Type: CardGotcha, Repos: []string{"cli"}, Title: "The linter\nscore: 10", Body: "Run mise install first."}, path: "cards/the-linter-score-10.md", field: "title", value: "The linter\nscore: 10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewCard(tt.draft, day(2026, time.December, 15))

			var got CardError
			if !errors.As(err, &got) {
				t.Fatalf("error = %v, want a CardError", err)
			}
			if got.Path != tt.path || got.Field != tt.field || got.Value != tt.value {
				t.Errorf("error names %q, field %q, value %q; want %q, field %q, value %q", got.Path, got.Field, got.Value, tt.path, tt.field, tt.value)
			}
		})
	}
}

func TestCard_MarshalWritesTheFileItWasReadFrom(t *testing.T) {
	card, err := ParseCard("cards/linter-missing.md", []byte(validCard))
	if err != nil {
		t.Fatalf("ParseCard: %v", err)
	}

	if got := string(card.Marshal()); got != validCard {
		t.Errorf("Marshal wrote:\n%s\nwant:\n%s", got, validCard)
	}
}

func TestCard_NewThenMarshalThenParseGivesAnEqualCard(t *testing.T) {
	tests := []struct {
		name  string
		draft CardDraft
	}{
		{name: "a card with paths", draft: CardDraft{Type: CardHowTo, Repos: []string{"cli", "monorepo"}, Paths: []string{"internal/cli", "docs/adr"}, Title: "Add a command", Body: "One file per command.\n\n    go test ./..."}},
		{name: "a card with no paths", draft: CardDraft{Type: CardErrorFix, Repos: []string{"monorepo"}, Paths: []string{}, Title: "Port 5432: already in use", Body: "    lsof -i :5432\n\n---\n\n# Not a title\n\nStop the other Postgres."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			card, err := NewCard(tt.draft, day(2026, time.December, 15))
			if err != nil {
				t.Fatalf("NewCard: %v", err)
			}

			got, err := ParseCard(card.Path, card.Marshal())
			if err != nil {
				t.Fatalf("ParseCard: %v", err)
			}

			if !reflect.DeepEqual(got, card) {
				t.Errorf("read back %+v, want %+v", got, card)
			}
		})
	}
}

func TestNewCard_PathIsAPlainSlugOfTheTitle(t *testing.T) {
	tests := []struct {
		name  string
		title string
		want  string
	}{
		{name: "spaces and capitals", title: "Docker Desktop is not running", want: "cards/docker-desktop-is-not-running.md"},
		{name: "punctuation", title: "Port 5432: already in use!", want: "cards/port-5432-already-in-use.md"},
		{name: "a run of punctuation is one dash", title: "pnpm install -- fails (again)", want: "cards/pnpm-install-fails-again.md"},
		{name: "letters outside a to z", title: "Café déjà vu", want: "cards/caf-d-j-vu.md"},
		{name: "a title shaped like a path", title: "../../etc/passwd", want: "cards/etc-passwd.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewCard(CardDraft{Type: CardGotcha, Repos: []string{"cli"}, Title: tt.title, Body: "Body."}, day(2026, time.December, 15))
			if err != nil {
				t.Fatalf("NewCard: %v", err)
			}

			if got.Path != tt.want {
				t.Errorf("path = %q, want %q", got.Path, tt.want)
			}
		})
	}
}
