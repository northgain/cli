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
