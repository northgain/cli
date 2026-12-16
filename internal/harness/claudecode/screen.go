package claudecode

import "strings"

const (
	escape = 0x1b
	bell   = 0x07
)

// plain returns the text a person would read in what a terminal program wrote.
// Escape sequences are dropped, and a jump of the cursor along a line reads as one space.
// A sequence cut off at the end is dropped, so the text of a longer write starts with the text of a shorter one.
func plain(raw []byte) string {
	var text strings.Builder
	space := func() {
		if text.Len() > 0 {
			if last := text.String()[text.Len()-1]; last != ' ' && last != '\n' {
				text.WriteByte(' ')
			}
		}
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == escape && i+1 < len(raw) && raw[i+1] == '[':
			// A control sequence: parameter bytes, then one final byte from @ to ~.
			j := i + 2
			for j < len(raw) && (raw[j] < '@' || raw[j] > '~') {
				j++
			}
			// Claude Code draws the gap between words by moving the cursor along the line, and a new row by moving it to one.
			if j < len(raw) {
				switch raw[j] {
				case 'G', 'C':
					space()
				case 'B', 'E', 'H', 'f', 'd':
					text.WriteByte('\n')
				}
			}
			i = j
		case c == escape && i+1 < len(raw) && raw[i+1] == ']':
			// An operating system command, such as a link, ends at a bell or at ESC \.
			j := i + 2
			for j < len(raw) && raw[j] != bell && raw[j] != escape {
				j++
			}
			if j < len(raw) && raw[j] == escape {
				j++
			}
			i = j
		case c == escape:
			// Any other escape is ESC, bytes from space to /, then one final byte.
			j := i + 1
			for j < len(raw) && raw[j] >= ' ' && raw[j] <= '/' {
				j++
			}
			i = j
		case c == '\n':
			text.WriteByte('\n')
		case c == ' ', c == '\r':
			space()
		case c < ' ' || c == 0x7f:
		default:
			text.WriteByte(c)
		}
	}
	return text.String()
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
