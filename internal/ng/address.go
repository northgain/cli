package ng

import (
	"path/filepath"
	"strings"
)

// WithoutCredentials drops the password or token a git address may carry, so it is never printed or passed to git.
// It reads the address as text, because one a URL parser refuses can still carry a password.
// Over ssh the part before @ is a user name, such as git, and stays unless it also holds a password.
func WithoutCredentials(address string) string {
	scheme, rest, isURL := strings.Cut(address, "://")
	prefix := scheme + "://"
	if !isURL {
		scheme, rest, prefix = "ssh", address, ""
	}
	at := strings.LastIndex(rest, "@")
	switch {
	case at < 0 || filepath.IsAbs(address):
		return address
	case strings.Contains(strings.ToLower(scheme), "ssh") && !strings.Contains(rest[:at], ":"):
		return address
	}
	return prefix + rest[at+1:]
}
