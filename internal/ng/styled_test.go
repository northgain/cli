package ng

import (
	"slices"
	"testing"
)

func TestReadStyled(t *testing.T) {
	tests := []struct {
		name   string
		screen string
		want   [][]StyledChar
	}{
		{name: "plain text", screen: "a", want: [][]StyledChar{{{Char: 'a'}}}},
		{name: "a style goes on over a line's end", screen: "\x1b[2ma\nb\x1b[0mc", want: [][]StyledChar{{{Char: 'a', Faint: true}}, {{Char: 'b', Faint: true}, {Char: 'c'}}}},
		{name: "several styles in one sequence", screen: "\x1b[0;2;7;38;2;1;2;3;48;5;9mé", want: [][]StyledChar{{{Char: 'é', Faint: true, Reverse: true, Foreground: "2;1;2;3", Background: "5;9"}}}},
		{name: "each style ends", screen: "\x1b[2;7;31;44m\x1b[22;27;39;49ma", want: [][]StyledChar{{{Char: 'a'}}}},
		{name: "a bright colour", screen: "\x1b[91;102ma", want: [][]StyledChar{{{Char: 'a', Foreground: "91", Background: "102"}}}},
		{name: "an underline's colour is not a style", screen: "\x1b[58;2;255;7;2ma\x1b[58;5;2mb", want: [][]StyledChar{{{Char: 'a'}, {Char: 'b'}}}},
		{name: "a link and a control character are not text", screen: "\x1b]8;;https://example.com\x1b\\a\x0e\x1b]8;;\x1b\\b", want: [][]StyledChar{{{Char: 'a'}, {Char: 'b'}}}},
		{name: "a sequence cut short", screen: "a\x1b[38;2", want: [][]StyledChar{{{Char: 'a'}}}},
		{name: "a colour cut short", screen: "\x1b[38;2ma", want: [][]StyledChar{{{Char: 'a', Foreground: "2"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ReadStyled(tt.screen)

			if !slices.EqualFunc(got, tt.want, slices.Equal[[]StyledChar]) {
				t.Errorf("ReadStyled() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
