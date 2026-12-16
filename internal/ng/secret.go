package ng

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
