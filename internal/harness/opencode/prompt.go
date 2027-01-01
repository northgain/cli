package opencode

import (
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

const (
	// edge is the left side of the prompt and of each message, and corner ends the prompt's below them, where under is drawn along it.
	edge   = '┃'
	corner = '╹'
	under  = '▀'
	// between parts the agent from its model on the prompt's last line.
	between = '·'
)

// Prompt reads the box that ends in a corner: its last line names the agent and the model, and what is typed is above it.
// Messages have the same edge right above the box, on another background. A question takes the box's place, and has no corner.
func (Harness) Prompt(screen string) ng.Prompt {
	lines := ng.ReadStyled(screen)
	bottom, left := findCorner(lines)
	if bottom < 0 || len(lines[bottom]) <= left+1 {
		return ng.Prompt{}
	}
	// The line under the box is drawn in the box's background.
	background := lines[bottom][left+1].Foreground
	width := 0
	for _, c := range lines[bottom][left+1:] {
		if c.Char != under {
			break
		}
		width++
	}
	var box [][]ng.StyledChar
	for _, line := range slices.Backward(lines[:bottom]) {
		inside, ok := insideBox(line, left, width, background)
		if !ok {
			break
		}
		box = append(box, inside)
	}
	if len(box) == 0 {
		return ng.Prompt{}
	}
	// box[0] is the last line. While what is typed is a shell command it names no model, and even ng's own line would run as one.
	at := slices.IndexFunc(box[0], func(c ng.StyledChar) bool { return c.Char == between })
	if at < 0 {
		return ng.Prompt{}
	}
	quiet := box[0][at].Foreground
	slices.Reverse(box)
	return ng.PromptOf(textOf(box[:len(box)-1], quiet))
}

func findCorner(lines [][]ng.StyledChar) (line, column int) {
	for i, chars := range slices.Backward(lines) {
		first := slices.IndexFunc(chars, func(c ng.StyledChar) bool { return c.Char != ' ' })
		if first >= 0 && chars[first].Char == corner {
			return i, first
		}
	}
	return -1, 0
}

// insideBox is the part of line in the box whose edge is at left. A sidebar can be beside the box, and a paste stands on a background of its own.
func insideBox(line []ng.StyledChar, left, width int, background string) ([]ng.StyledChar, bool) {
	if len(line) <= left+1 || line[left].Char != edge || line[left+1].Background != background {
		return nil, false
	}
	return line[left+1 : min(left+1+width, len(line))], true
}

// textOf is what was typed. An empty prompt shows a hint, all of it in the quiet colour, which nothing typed is wholly in.
func textOf(lines [][]ng.StyledChar, quiet string) string {
	var text strings.Builder
	typed := false
	for _, line := range lines {
		for _, c := range line {
			typed = typed || c.Char != ' ' && c.Foreground != quiet
			text.WriteRune(c.Char)
		}
		text.WriteByte('\n')
	}
	if !typed {
		return ""
	}
	return text.String()
}

// StashKey is empty: OpenCode sets a draft aside only after it has read the keys that follow, which would send it, and nothing else keeps a key pressed meanwhile out of the line.
func (Harness) StashKey() ng.Key { return "" }
