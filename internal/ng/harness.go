package ng

import (
	"context"
	"regexp"
)

var harnessID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsHarnessID reports whether id has the shape of a harness ID, which is written into config.toml as it is.
func IsHarnessID(id string) bool {
	return harnessID.MatchString(id)
}

// Harness is a coding agent program that ng runs agents with: how the user signs in to it, and what its credential looks like.
type Harness interface {
	// ID names the harness in config.toml and in the Keychain, and never changes.
	ID() string
	// Name is how the harness is shown to the user.
	Name() string
	// SignIn runs the harness's own sign-in and returns the credential it hands back.
	// It asks through ask when the sign-in needs a code, and returns context.Canceled when the user gives up.
	SignIn(ctx context.Context, ask CodeAsker) (Secret, error)
	// CheckCredential says why a stored credential is malformed, and is nil when it is not. It never repeats the credential.
	CheckCredential(credential Secret) error
}

// CodeRequest is what a harness's sign-in shows the user when it needs a code from them.
type CodeRequest struct {
	// URL is the page that shows the code.
	URL string
	// Problem is why the last code was refused, in the harness's words, and is empty the first time.
	Problem string
}

// CodeAsker asks the user for the code a harness's sign-in shows in the browser.
type CodeAsker interface {
	// AskCode returns context.Canceled when the user gives up, and ctx's error when ctx ends.
	// A harness asks one question at a time, so calls never overlap.
	AskCode(ctx context.Context, req CodeRequest) (Secret, error)
}
