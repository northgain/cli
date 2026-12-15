// Package ng holds the domain: pure types and rules, with no I/O.
package ng

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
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
	cardMinScore  = 0
	cardMaxScore  = 10
	cardNewScore  = 5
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

// CardError says which field of which card file broke the format, and the value seen there.
type CardError struct {
	Path    string
	Field   string
	Value   string
	Problem string
}

func (e CardError) Error() string {
	return fmt.Sprintf("%s: %s %q %s", e.Path, e.Field, e.Value, e.Problem)
}

// ParseCard reads and checks the bytes of the card file at path.
func ParseCard(path string, data []byte) (Card, error) {
	fields, markdown, err := splitCard(path, string(data))
	if err != nil {
		return Card{}, err
	}
	card := Card{Path: path, Type: CardType(fields["type"])}
	if card.Repos, err = parseCardList(path, "repos", fields["repos"]); err != nil {
		return Card{}, err
	}
	if paths := fields["paths"]; paths != "" {
		if card.Paths, err = parseCardList(path, "paths", paths); err != nil {
			return Card{}, err
		}
	}
	if card.Created, err = parseCardDay(path, "created", fields["created"]); err != nil {
		return Card{}, err
	}
	if card.Checked, err = parseCardDay(path, "checked", fields["checked"]); err != nil {
		return Card{}, err
	}
	if card.Score, err = parseCardScore(path, fields["score"]); err != nil {
		return Card{}, err
	}
	heading, body, _ := strings.Cut(trimCardBlankLines(markdown), "\n")
	title, isHeading := strings.CutPrefix(heading, cardHeading)
	if !isHeading {
		return Card{}, CardError{Path: path, Field: "title", Value: heading, Problem: "must be a # heading on the first line after the frontmatter"}
	}
	card.Title = strings.TrimSpace(title)
	card.Body = trimCardBlankLines(body)
	if err := card.check(); err != nil {
		return Card{}, err
	}
	return card, nil
}

// CardDraft is what the author of a new card supplies.
type CardDraft struct {
	Type  CardType
	Repos []string
	Paths []string
	Title string
	Body  string
}

// NewCard builds and checks a card written on day, at the starting score.
func NewCard(draft CardDraft, day time.Time) (Card, error) {
	year, month, dayOfMonth := day.Date()
	written := time.Date(year, month, dayOfMonth, 0, 0, 0, 0, time.UTC)
	title := strings.TrimSpace(draft.Title)
	slug := cardSlug(title)
	card := Card{
		Path: "cards/" + slug + ".md",
		Type: draft.Type,
		// Appending to nil keeps an empty list nil, as ParseCard reads it.
		Repos:   append([]string(nil), draft.Repos...),
		Paths:   append([]string(nil), draft.Paths...),
		Created: written,
		Checked: written,
		Score:   cardNewScore,
		Title:   title,
		Body:    trimCardBlankLines(draft.Body),
	}
	if err := card.check(); err != nil {
		return Card{}, err
	}
	if slug == "" {
		return Card{}, CardError{Path: card.Path, Field: "title", Value: title, Problem: "must hold a letter or a digit, to name the file"}
	}
	return card, nil
}

func cardSlug(title string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			slug.WriteRune(r)
		case slug.Len() > 0 && !strings.HasSuffix(slug.String(), "-"):
			slug.WriteByte('-')
		}
	}
	return strings.TrimSuffix(slug.String(), "-")
}

// Marshal writes the card as the bytes of its file.
func (c Card) Marshal() []byte {
	lines := []string{
		cardFence,
		"type: " + string(c.Type),
		"repos: " + formatCardList(c.Repos),
		"paths: " + formatCardList(c.Paths),
		"created: " + c.Created.Format(cardDayLayout),
		"checked: " + c.Checked.Format(cardDayLayout),
		"score: " + strconv.Itoa(c.Score),
		cardFence,
		"",
		cardHeading + c.Title,
		"",
		c.Body,
		"",
	}
	return []byte(strings.Join(lines, "\n"))
}

func splitCard(path, text string) (fields map[string]string, markdown string, err error) {
	refuse := func(field, value, problem string) (map[string]string, string, error) {
		return nil, "", CardError{Path: path, Field: field, Value: value, Problem: problem}
	}
	keys := []string{"type", "repos", "paths", "created", "checked", "score"}
	lines := strings.Split(text, "\n")
	if lines[0] != cardFence {
		return refuse("frontmatter", lines[0], "must open the file with a --- line")
	}
	lines = lines[1:]
	end := slices.Index(lines, cardFence)
	if end < 0 {
		return refuse("frontmatter", "", "must close with a --- line")
	}
	fields = map[string]string{}
	for _, line := range lines[:end] {
		key, value, isField := strings.Cut(line, ":")
		if !isField {
			return refuse("frontmatter", line, "must be a key: value line")
		}
		value = strings.TrimSpace(value)
		if !slices.Contains(keys, key) {
			return refuse("frontmatter", line, "is not a card field")
		}
		if _, seen := fields[key]; seen {
			return refuse(key, value, "is given twice")
		}
		fields[key] = value
	}
	for _, key := range keys {
		if _, given := fields[key]; !given && key != "paths" {
			return refuse(key, "", "is missing")
		}
	}
	return fields, strings.Join(lines[end+1:], "\n"), nil
}

func parseCardList(path, field, value string) ([]string, error) {
	inner, isList := strings.CutPrefix(value, "[")
	if isList {
		inner, isList = strings.CutSuffix(inner, "]")
	}
	if !isList {
		return nil, CardError{Path: path, Field: field, Value: value, Problem: "must be a list such as [cli, monorepo]"}
	}
	if strings.TrimSpace(inner) == "" {
		return nil, nil
	}
	var items []string
	for item := range strings.SplitSeq(inner, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			return nil, CardError{Path: path, Field: field, Value: value, Problem: "has an empty item"}
		}
		items = append(items, item)
	}
	return items, nil
}

func parseCardDay(path, field, value string) (time.Time, error) {
	day, err := time.Parse(cardDayLayout, value)
	if err != nil {
		return time.Time{}, CardError{Path: path, Field: field, Value: value, Problem: "must be a day written as YYYY-MM-DD"}
	}
	return day, nil
}

func parseCardScore(path, value string) (int, error) {
	score, err := strconv.Atoi(value)
	// Atoi also reads +5 and 05, which Marshal would not write back.
	if err != nil || strconv.Itoa(score) != value {
		return 0, CardError{Path: path, Field: "score", Value: value, Problem: "must be a whole number"}
	}
	return score, nil
}

func (c Card) check() error {
	refuse := func(field, value, problem string) error {
		return CardError{Path: c.Path, Field: field, Value: value, Problem: problem}
	}
	switch c.Type {
	case CardErrorFix, CardGotcha, CardHowTo:
	default:
		return refuse("type", string(c.Type), "must be error-fix, gotcha or how-to")
	}
	if len(c.Repos) == 0 {
		return refuse("repos", formatCardList(c.Repos), "must name at least one repo")
	}
	for _, repo := range c.Repos {
		if !isCardRepo(repo) {
			return refuse("repos", repo, "must be a repo name made of letters, digits, dots, dashes and underscores")
		}
	}
	for _, path := range c.Paths {
		if !isCardPath(path) {
			return refuse("paths", path, "must be a path inside its repo, with no leading dash, comma or bracket")
		}
	}
	if c.Checked.Before(c.Created) {
		return refuse("checked", c.Checked.Format(cardDayLayout), "must not be before created")
	}
	if c.Score < cardMinScore || c.Score > cardMaxScore {
		return refuse("score", strconv.Itoa(c.Score), fmt.Sprintf("must be from %d to %d", cardMinScore, cardMaxScore))
	}
	if c.Title == "" {
		return refuse("title", c.Title, "is missing")
	}
	if strings.ContainsFunc(c.Title, unicode.IsControl) {
		return refuse("title", c.Title, "must be one line of plain text")
	}
	if c.Body == "" {
		return refuse("body", c.Body, "must not be empty")
	}
	for line := range strings.SplitSeq(c.Body, "\n") {
		if strings.ContainsFunc(line, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) {
			return refuse("body", line, "must be plain text, with no control character but a tab")
		}
	}
	return nil
}

// trimCardBlankLines keeps the indent of the first line, which Markdown reads as code.
func trimCardBlankLines(text string) string {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	for {
		line, rest, found := strings.Cut(text, "\n")
		if !found || strings.TrimSpace(line) != "" {
			return text
		}
		text = rest
	}
}

func isCardRepo(name string) bool {
	isAlphanumeric := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	}
	if name == "" || !isAlphanumeric(rune(name[0])) {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return !isAlphanumeric(r) && !strings.ContainsRune("._-", r)
	})
}

func isCardPath(path string) bool {
	if path == "" || path != strings.TrimSpace(path) || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "-") {
		return false
	}
	if strings.ContainsAny(path, ",[]") || strings.ContainsFunc(path, unicode.IsControl) {
		return false
	}
	return !slices.Contains(strings.Split(path, "/"), "..")
}

func formatCardList(items []string) string {
	return "[" + strings.Join(items, ", ") + "]"
}
