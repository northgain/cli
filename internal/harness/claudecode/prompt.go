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
		return ng.PromptOf(textOf(typed))
	}
	return ng.Prompt{}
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
