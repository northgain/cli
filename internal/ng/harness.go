package ng

import (
	"context"
	"regexp"
)

var harnessID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsHarnessID reports whether id has the shape of a harness or provider ID, which is written into config.toml and the Keychain as it is.
func IsHarnessID(id string) bool {
	return harnessID.MatchString(id)
}

// Harness is a coding agent program that ng runs agents with: how the user logs in to it, and what its credentials look like.
type Harness interface {
	// ID names the harness in config.toml and in the Keychain, and never changes.
	ID() string
	// Name is how the harness is shown to the user.
	Name() string
	// Providers is the ID of each model provider the harness can log in to, and never changes.
	Providers() []string
	// Login runs the harness's own login to provider and returns the credential it hands back.
	// It asks through ask when the login needs a code, and returns context.Canceled when the user gives up.
	Login(ctx context.Context, provider string, ask CodeAsker) (Secret, error)
	// CheckCredential says why a stored credential for provider is malformed, and is nil when it is not. It never repeats the credential.
	CheckCredential(provider string, credential Secret) error
}

// LoginAccount names the Keychain entry that holds a harness's login to one provider.
func LoginAccount(harness, provider string) string {
	return harness + "." + provider
}

// CodeRequest is what a harness's login shows the user when it needs a code from them.
type CodeRequest struct {
	// URL is the page that shows the code.
	URL string
	// Problem is why the last code was refused, in the harness's words, and is empty the first time.
	Problem string
}

// CodeAsker asks the user for the code a harness's login shows in the browser.
type CodeAsker interface {
	// AskCode returns context.Canceled when the user gives up, and ctx's error when ctx ends.
	// A harness asks one question at a time, so calls never overlap.
	AskCode(ctx context.Context, req CodeRequest) (Secret, error)
}
