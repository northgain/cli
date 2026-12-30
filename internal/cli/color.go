package cli

// WantsColor follows no-color.org: color only on a terminal, and never when NO_COLOR is set.
func WantsColor(noColor, term string, isTerminal bool) bool {
	return isTerminal && noColor == "" && !IsDumbTerminal(term)
}

// IsDumbTerminal reports whether a terminal of this kind takes no escape codes, so nothing can be drawn or colored on it.
func IsDumbTerminal(term string) bool { return term == "dumb" }

// ShowsFullColor reports whether a terminal whose COLORTERM is colorTerm says it shows full colour, as most that do say.
func ShowsFullColor(colorTerm string) bool { return colorTerm == "truecolor" || colorTerm == "24bit" }

const (
	green = "\x1b[32m"
	red   = "\x1b[31m"
	dim   = "\x1b[2m"
)

func paint(text, code string, color bool) string {
	if !color {
		return text
	}
	return code + text + "\x1b[0m"
}

// checkMark is a green ✓ for something that is ok, and a red ✗ for something that is not.
func checkMark(ok, color bool) string {
	if ok {
		return paint("✓", green, color)
	}
	return paint("✗", red, color)
}
