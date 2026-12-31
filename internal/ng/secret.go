package ng

import (
	"cmp"
	"slices"
	"strings"
)

const redacted = "[redacted]"

// Secret is a value that is never printed, logged or written to a file.
type Secret struct {
	// A pointer, so that printing a struct that holds a Secret shows an address and never the value.
	value *string
}

// NewSecret returns a Secret that holds value.
func NewSecret(value string) Secret {
	return Secret{value: &value}
}

// Reveal returns the value, for the one caller that hands it to where it is kept or used.
func (s Secret) Reveal() string {
	if s.value == nil {
		return ""
	}
	return *s.value
}

// String prints a placeholder, never the value.
func (Secret) String() string { return redacted }

// GoString prints a placeholder, never the value.
func (Secret) GoString() string { return redacted }

// secretPiece is how many characters of a secret in a row Redact replaces wherever they are,
// so a secret a line's end, a border or a cut split in two is still replaced.
const secretPiece = 12

// Redact makes text safe to show: control characters dropped, then each secret replaced with [redacted], whole or in pieces.
// Dropping first means a control character inside a token cannot hide it from the replacement.
func Redact(text string, secrets []Secret) string {
	text = Printable(text)
	values := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if value := Printable(secret.Reveal()); value != "" {
			values = append(values, value)
		}
	}
	// A longer value first, so one that holds another is replaced whole.
	slices.SortFunc(values, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, value := range values {
		text = strings.ReplaceAll(text, value, redacted)
	}
	return withoutPieces(text, values)
}

// withoutSecretStart drops the end of text when it is how a secret starts, as text cut short inside one ends.
func withoutSecretStart(text string, secrets []Secret) string {
	cut := 0
	for _, secret := range secrets {
		value := Printable(secret.Reveal())
		for n := min(len(value)-1, len(text)); n > cut; n-- {
			if strings.HasSuffix(text, value[:n]) {
				cut = n
				break
			}
		}
	}
	return text[:len(text)-cut]
}

// withoutPieces replaces each run of text made of secretPiece characters in a row of one of values, and as much after it as goes on so.
func withoutPieces(text string, values []string) string {
	pieces := map[string]bool{}
	for _, value := range values {
		for i := 0; i+secretPiece <= len(value); i++ {
			pieces[value[i:i+secretPiece]] = true
		}
	}
	if len(pieces) == 0 {
		return text
	}
	var shown strings.Builder
	for i := 0; i < len(text); {
		if i+secretPiece > len(text) || !pieces[text[i:i+secretPiece]] {
			shown.WriteByte(text[i])
			i++
			continue
		}
		end := i + secretPiece
		for end < len(text) && pieces[text[end+1-secretPiece:end+1]] {
			end++
		}
		shown.WriteString(redacted)
		i = end
	}
	return shown.String()
}
