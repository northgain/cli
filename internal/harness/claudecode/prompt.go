package claudecode

import (
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

const (
	rule = '─'
	// pointer starts the prompt, and shellPointer takes its place while what is typed is a shell command.
	pointer      = '❯'
	shellPointer = '!'
	commandStart = "/"
	// modes start the line under the prompt, one for each way of working, after vimInsert in vim's. stashed ends it while the stash holds a draft.
	modes     = "⏵⏸"
	vimInsert = "--INSERT--"
	stashed   = "draftstashed"
)

// Prompt reads the prompt between the last two rules drawn across the screen. A question or a menu takes the prompt's place, and is not one.
func (Harness) Prompt(screen string) ng.Prompt {
	lines := ng.ReadStyled(screen)
	below := lastRule(lines)
	if below < 0 {
		return ng.Prompt{}
	}
	above := lastRule(lines[:below])
	if above < 0 || len(lines[above]) != len(lines[below]) || above+1 == below {
		return ng.Prompt{}
	}
	footer := footerOf(lines[below+1:])
	if slices.ContainsFunc(footer, takesKeys) {
		return ng.Prompt{}
	}
	typed := slices.Clone(lines[above+1 : below])
	if len(typed[0]) == 0 {
		return ng.Prompt{}
	}
	switch typed[0][0].Char {
	case shellPointer:
		// Sent, even ng's own line would run as a command.
		return ng.PromptOf(string(shellPointer) + textOf(typed))
	case pointer:
		typed[0] = typed[0][1:]
		text := textOf(typed)
		prompt := ng.PromptOf(text)
		// A command that was set aside does not come back by itself.
		if stashFree(footer) && !strings.HasPrefix(text, commandStart) {
			return prompt.WithStashFree()
		}
		return prompt
	}
	return ng.Prompt{}
}

// StashKey moves the draft to Claude Code's one stash, which it brings back once the next prompt is sent. keybindings.json binds it,
// after ctrl-x too, since a chord the user began would otherwise swallow it.
func (Harness) StashKey() ng.Key { return ng.KeyStash }

// footerOf drops the spaces, since a narrow screen cuts and wraps at them.
func footerOf(below [][]ng.StyledChar) []string {
	footer := make([]string, 0, len(below))
	for _, line := range below {
		var text strings.Builder
		for _, c := range line {
			if c.Char != ' ' {
				text.WriteRune(c.Char)
			}
		}
		footer = append(footer, strings.TrimPrefix(text.String(), vimInsert))
	}
	return footer
}

// takesKeys finds a search of the history, which puts its box before the mode and takes every key. Its label wraps on a narrow screen, so it is no sure sign.
func takesKeys(line string) bool { return strings.IndexAny(line, modes) > 0 }

// stashFree is sure only of a footer that starts with the mode: anything before it may have the keys or hide whether a draft is stashed.
func stashFree(footer []string) bool {
	text := strings.Join(footer, "")
	return strings.IndexAny(text, modes) == 0 && !strings.Contains(text, stashed)
}

func lastRule(lines [][]ng.StyledChar) int {
	for i, line := range slices.Backward(lines) {
		if len(line) > 0 && !slices.ContainsFunc(line, func(c ng.StyledChar) bool { return c.Char != rule }) {
			return i
		}
	}
	return -1
}

// textOf is what was typed. An empty prompt shows a hint in faint letters, the first of them under the cursor, which shows it reversed and not faint.
func textOf(lines [][]ng.StyledChar) string {
	var text strings.Builder
	hint := false
	underCursor := 0
	for _, line := range lines {
		for _, c := range line {
			if c.Faint {
				hint = true
				continue
			}
			if c.Reverse && c.Char != ' ' {
				underCursor++
			}
			text.WriteRune(c.Char)
		}
		text.WriteByte('\n')
	}
	typed := strings.Join(strings.Fields(text.String()), "")
	if hint && underCursor == 1 && len([]rune(typed)) == 1 {
		return ""
	}
	return typed
}
