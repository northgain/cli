package ng

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// plainName is a name that prints as it is written, which every name ng makes has.
var plainName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ErrNoOneToAsk means a run needed a question answered and had no one to ask, so it changed nothing.
var ErrNoOneToAsk = errors.New("no one to ask")

// NameError means a name the caller gave is not one the use case can take.
type NameError struct {
	// What is the kind of name it takes, as in "an added harness".
	What string
	// Name is what was given, and is empty when none was.
	Name string
	// Valid is every name it takes.
	Valid []string
	// Looked is each place the name was looked for, and is empty when there is only one place it could be.
	Looked []string
	// Empty says why Valid is empty and what to do, as in "none is added: run ng setup".
	Empty string
}

func (e NameError) Error() string {
	if len(e.Looked) == 0 {
		return e.refusal()
	}
	return e.refusal() + "; ng looked in " + strings.Join(e.Looked, ", ")
}

func (e NameError) refusal() string {
	given := "name " + e.What
	if e.Name != "" {
		given = fmt.Sprintf("%q is not %s", e.Name, e.What)
	}
	if len(e.Valid) == 0 {
		if e.Empty == "" {
			return given
		}
		return given + ", and " + e.Empty
	}
	valid := make([]string, 0, len(e.Valid))
	// A name from a file can hold anything, and a line end or escape in it would change what the terminal shows.
	for _, name := range e.Valid {
		if !plainName.MatchString(name) {
			name = strconv.Quote(name)
		}
		valid = append(valid, name)
	}
	return given + ": pick from " + strings.Join(valid, ", ")
}

// Printable is text from inside a container with every control character but the line end and the tab removed, and every one that turns the text around,
// so what an agent writes cannot drive the user's terminal or read as something else.
func Printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !actsOnTerminal(r) {
			return r
		}
		return -1
	}, text)
}

// actsOnTerminal is true for a character a terminal obeys, or one that turns text around, rather than shows. Tab and the line end are among them.
func actsOnTerminal(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

// HeldElsewhere says another ng holds the lock of what it is changing. what is its kind, as in "agent".
func HeldElsewhere(name, what string) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  "Another ng is already changing " + name,
		Detail:   "ng changes one " + what + " from one place at a time",
		Fix:      "wait for it to finish, then run this again",
	}
}
