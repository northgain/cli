package cli

import (
	_ "embed"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The two words are separate files so each can carry its own gradient.
//
//go:embed banner_northgain.txt
var bannerNorthGain string

//go:embed banner_cli.txt
var bannerCLI string

func newBanner(color bool) string {
	northGain, cli := bannerNorthGain, bannerCLI
	if color {
		northGain = gradient(northGain, []int{196, 202, 208, 214})
		cli = gradient(cli, []int{117, 75, 39, 33, 27})
	}
	left, right := lines(northGain), lines(cli)

	var b strings.Builder
	for i := range left {
		b.WriteString(left[i] + "  " + right[i] + "\n")
	}
	return b.String()
}

// gradient gives each column one of the 256-palette colours in every line, so the letters read as one sweep.
func gradient(text string, colours []int) string {
	width := 0
	for _, line := range lines(text) {
		width = max(width, utf8.RuneCountInString(line))
	}

	var b strings.Builder
	for _, line := range lines(text) {
		current, column := 0, 0
		for _, r := range line {
			if colour := colours[column*len(colours)/width]; r != ' ' && colour != current {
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

func lines(text string) []string {
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}
