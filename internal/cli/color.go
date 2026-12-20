package cli

// WantsColor follows no-color.org: color only on a terminal, and never when NO_COLOR is set.
func WantsColor(noColor, term string, isTerminal bool) bool {
	return isTerminal && noColor == "" && term != "dumb"
}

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
