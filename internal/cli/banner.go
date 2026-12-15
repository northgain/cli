package cli

import (
	_ "embed"
	"fmt"
	"strings"
	"unicode/utf8"
)

//go:embed banner.txt
var banner string

// rainbow colours text left to right along the 256-colour wheel, each column the same colour in every line.
func rainbow(text string) string {
	wheel := []int{196, 202, 208, 214, 220, 226, 190, 154, 118, 82, 46, 48, 50, 51, 45, 39, 33, 27, 57, 93, 129, 165, 201}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	width := 0
	for _, line := range lines {
		width = max(width, utf8.RuneCountInString(line))
	}

	var b strings.Builder
	for _, line := range lines {
		current, column := 0, 0
		for _, r := range line {
			if colour := wheel[column*len(wheel)/width]; r != ' ' && colour != current {
				fmt.Fprintf(&b, "\x1b[38;5;%dm", colour)
				current = colour
			}
			b.WriteRune(r)
			column++
		}
		if current != 0 {
			b.WriteString("\x1b[0m")
		}
		b.WriteByte('\n')
	}
	return b.String()
}
