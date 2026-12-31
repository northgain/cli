package ng

import "strings"

// InWords joins items as a sentence does: "a", "a and b", "a, b and c".
func InWords(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
