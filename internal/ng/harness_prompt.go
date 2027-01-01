package ng

import "strings"

// Prompt is what a harness's prompt holds that was not sent, as read from its screen. The zero value is a prompt ng could not find.
// It never shows the text, which is the user's.
type Prompt struct {
	found bool
	// text is without its spaces, since a prompt wraps where it likes.
	text string
	// stashFree is never part of what the prompt holds.
	stashFree bool
}

// PromptOf is a prompt that holds text, or nothing when text is blank.
func PromptOf(text string) Prompt {
	return Prompt{found: true, text: strings.Join(strings.Fields(text), "")}
}

// Found reports whether the prompt was on the screen.
func (p Prompt) Found() bool { return p.found }

// Empty reports whether the prompt was found and holds nothing.
func (p Prompt) Empty() bool { return p.found && p.text == "" }

// Holds reports whether the prompt holds line and nothing else, however it is wrapped.
func (p Prompt) Holds(line string) bool { return p.text != "" && p.text == PromptOf(line).text }

// WithStashFree is the prompt with its harness's stash known to be empty, so that what it holds can be set aside there and comes back by itself.
func (p Prompt) WithStashFree() Prompt {
	p.stashFree = true
	return p
}

// StashFree reports whether what the prompt holds can be set aside. It is false when the harness could not tell.
func (p Prompt) StashFree() bool { return p.found && p.stashFree }

// String says how the prompt stands, and never what it holds.
func (p Prompt) String() string {
	switch {
	case !p.found:
		return "not found"
	case p.text == "":
		return "empty"
	}
	return "[redacted]"
}
