package cli

// WantsColor follows no-color.org: colour only on a terminal, and never when NO_COLOR is set.
func WantsColor(noColor, term string, isTerminal bool) bool {
	return isTerminal && noColor == "" && term != "dumb"
}
