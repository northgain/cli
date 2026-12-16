package ng

import "regexp"

var harnessID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsHarnessID reports whether id has the shape of a harness ID, which is written into config.toml as it is.
func IsHarnessID(id string) bool {
	return harnessID.MatchString(id)
}

// Harness is a coding agent program that ng runs agents with: how the user makes a token for it, and what its tokens look like.
type Harness interface {
	// ID names the harness in config.toml and in the Keychain, and never changes.
	ID() string
	// Name is how the harness is shown to the user.
	Name() string
	// Providers is the ID of each model provider the harness can log in to, and never changes.
	Providers() []string
	// Directions says how the user makes the token for provider, as lines to show them. ng never runs the harness to log in.
	Directions(provider string) (string, error)
	// CheckCredential says why a stored credential for provider is malformed, and is nil when it is not. It never repeats the credential.
	CheckCredential(provider string, credential Secret) error
}

// LoginAccount names the Keychain entry that holds a harness's login to one provider.
func LoginAccount(harness, provider string) string {
	return harness + "." + provider
}
