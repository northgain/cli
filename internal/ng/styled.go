package ng

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// StyledChar is one character of a captured screen, with what a reader of a harness's prompt tells apart.
// Colours are as the terminal was told them, such as 2;128;128;128, and empty for its own.
type StyledChar struct {
	Char       rune
	Foreground string
	Background string
	Faint      bool
	Reverse    bool
}

// ReadStyled reads a screen captured with its styles, line by line. A style goes on until the next, across lines.
func ReadStyled(screen string) [][]StyledChar {
	var lines [][]StyledChar
	var style StyledChar
	for text := range strings.SplitSeq(screen, "\n") {
		var line []StyledChar
		for text != "" {
			if rest, ok := strings.CutPrefix(text, "\x1b"); ok {
				text = style.escape(rest)
				continue
			}
			char, size := utf8.DecodeRuneInString(text)
			text = text[size:]
			if unicode.IsControl(char) {
				continue
			}
			style.Char = char
			line = append(line, style)
		}
		lines = append(lines, line)
	}
	return lines
}

// escape applies the escape sequence text goes on with, without its first character, and returns what follows it. Only colours and looks change the style.
func (s *StyledChar) escape(text string) string {
	switch {
	case strings.HasPrefix(text, "["):
		end := strings.IndexFunc(text[1:], func(r rune) bool { return r >= '@' && r <= '~' })
		if end < 0 {
			return ""
		}
		if text[1+end] == 'm' {
			s.apply(strings.Split(text[1:1+end], ";"))
		}
		return text[2+end:]
	case strings.HasPrefix(text, "]"):
		// A link, which ends with the escape sequence ESC \.
		_, rest, _ := strings.Cut(text, "\x1b\\")
		return rest
	case text == "":
		return ""
	}
	_, size := utf8.DecodeRuneInString(text)
	return text[size:]
}

func (s *StyledChar) apply(codes []string) {
	for len(codes) > 0 {
		used := 1
		switch code := codes[0]; code {
		case "", "0":
			*s = StyledChar{}
		case "2":
			s.Faint = true
		case "22":
			s.Faint = false
		case "7":
			s.Reverse = true
		case "27":
			s.Reverse = false
		case "39":
			s.Foreground = ""
		case "49":
			s.Background = ""
		case "38", "48", "58":
			used = min(extended(codes), len(codes))
			color := strings.Join(codes[1:used], ";")
			switch code {
			case "38":
				s.Foreground = color
			case "48":
				s.Background = color
			}
		default:
			s.named(code)
		}
		codes = codes[used:]
	}
}

// extended is how many codes a colour of 256 or of all colours takes, with the one that starts it.
func extended(codes []string) int {
	if len(codes) > 1 && codes[1] == "2" {
		return 5
	}
	return 3
}

// named keeps one of the sixteen colours by its code.
func (s *StyledChar) named(code string) {
	switch {
	case len(code) == 2 && (code[0] == '3' || code[0] == '9'):
		s.Foreground = code
	case len(code) == 2 && code[0] == '4', len(code) == 3 && strings.HasPrefix(code, "10"):
		s.Background = code
	}
}

// ScreenLook is how much of what a harness shows to read, and how: its last lines, with each line the terminal wrapped joined again, or with its styles, as ReadStyled reads them.
type ScreenLook struct {
	Lines  int
	Joined bool
	Styled bool
}
