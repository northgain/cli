package claudecode

import "testing"

func TestPlain(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "a jump to a column reads as one space", raw: "\x1b[2GPaste\x1b[8Gcode\x1b[13Ghere", want: "Paste code here"},
		{name: "a move right reads as one space", raw: "a\x1b[1Cb", want: "a b"},
		{name: "colours and cursor moves are dropped", raw: "\x1b[38;2;153;153;153m>\x1b[39m\x1b[1A\x1b[?25h", want: ">"},
		{name: "a link keeps only its text", raw: "\x1b]8;id=x;https://example.com/a\x07https://example.com/a\x1b]8;;\x07", want: "https://example.com/a"},
		{name: "a link ended by ESC backslash keeps only its text", raw: "\x1b]8;;https://example.com/a\x1b\\text", want: "text"},
		{name: "a character set switch is dropped", raw: "\x1b(B\x0fdone", want: "done"},
		{name: "a carriage return is dropped and a line end kept", raw: "one\r\r\ntwo", want: "one\ntwo"},
		{name: "spaces in a row read as one", raw: "a  \x1b[5G b", want: "a b"},
		{name: "a sequence cut off at the end is dropped", raw: "done\x1b[38;2", want: "done"},
		{name: "text beyond ASCII is kept", raw: "\x1b[38;2;255;107;128m✘\x1b[4GThat", want: "✘ That"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := plain([]byte(tt.raw)); got != tt.want {
				t.Errorf("plain(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}
