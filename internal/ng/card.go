// Package ng holds the domain: pure types and rules, with no I/O.
package ng

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CardType says what kind of knowledge a card holds.
type CardType string

// The card types the brain accepts.
const (
	CardErrorFix CardType = "error-fix"
	CardGotcha   CardType = "gotcha"
	CardHowTo    CardType = "how-to"
)

const (
	cardFence     = "---"
	cardDayLayout = "2006-01-02"
	cardHeading   = "# "
)

// Card is one brain card: the frontmatter, title and body of its file.
type Card struct {
	Path    string
	Type    CardType
	Repos   []string
	Paths   []string
	Created time.Time
	Checked time.Time
	Score   int
	Title   string
	Body    string
}

// ParseCard reads the bytes of the card file at path.
func ParseCard(path string, data []byte) (Card, error) {
	fields, markdown := splitCard(string(data))
	created, err := time.Parse(cardDayLayout, fields["created"])
	if err != nil {
		return Card{}, fmt.Errorf("%s: created: %w", path, err)
	}
	checked, err := time.Parse(cardDayLayout, fields["checked"])
	if err != nil {
		return Card{}, fmt.Errorf("%s: checked: %w", path, err)
	}
	score, err := strconv.Atoi(fields["score"])
	if err != nil {
		return Card{}, fmt.Errorf("%s: score: %w", path, err)
	}
	heading, body, _ := strings.Cut(strings.TrimSpace(markdown), "\n")
	return Card{
		Path:    path,
		Type:    CardType(fields["type"]),
		Repos:   parseCardList(fields["repos"]),
		Paths:   parseCardList(fields["paths"]),
		Created: created,
		Checked: checked,
		Score:   score,
		Title:   strings.TrimPrefix(heading, cardHeading),
		Body:    strings.TrimSpace(body),
	}, nil
}

func splitCard(text string) (fields map[string]string, markdown string) {
	fields = map[string]string{}
	_, rest, _ := strings.Cut(text, "\n")
	for {
		line, after, found := strings.Cut(rest, "\n")
		if line == cardFence || !found {
			return fields, after
		}
		key, value, _ := strings.Cut(line, ":")
		fields[key] = strings.TrimSpace(value)
		rest = after
	}
}

func parseCardList(value string) []string {
	var items []string
	for item := range strings.SplitSeq(strings.Trim(value, "[]"), ",") {
		items = append(items, strings.TrimSpace(item))
	}
	return items
}
