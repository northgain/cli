package ng

import (
	"errors"
	"path/filepath"
	"strings"
)

// WithoutCredentials drops the password or token a git address may carry, reading it as text, since one a URL parser refuses can still hold one.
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

// CheckAddress refuses a git address that could be read as an option, or that holds a password or token.
// It never repeats the address, since a mistyped one is where a pasted token ends up.
func CheckAddress(address string) error {
	switch {
	case address == "" || address != strings.TrimSpace(address) || strings.HasPrefix(address, "-"):
		return errors.New("must be the address of a git repo")
	case WithoutCredentials(address) != address:
		return errors.New("must not hold a password or token; git's credential helper supplies them")
	}
	return nil
}
