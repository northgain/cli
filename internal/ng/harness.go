package ng

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	harnessID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	keyRest   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

const addHarness = "ng harness add "

// noSuchHarness says ng has no harness by an ID that the settings file or the user gave.
func noSuchHarness(id string) string {
	return fmt.Sprintf("ng has no harness named %q", id)
}

// IsHarnessID reports whether id has the shape of a harness ID, which is written into config.toml as it is.
func IsHarnessID(id string) bool {
	return harnessID.MatchString(id)
}

// Harness is a coding agent program that ng runs agents with, and the providers it logs in to.
type Harness interface {
	// ID names the harness in config.toml and in the Keychain, and never changes.
	ID() string
	// Name is how the harness is shown to the user.
	Name() string
	// Providers is each model provider the harness can log in to.
	Providers() []Provider
}

// Provider is a model provider a harness logs in to, and the credential the user makes for it. ng never runs the harness to log in.
type Provider struct {
	// ID names the provider in the Keychain, and never changes.
	ID string
	// Directions says how the user makes the credential, as lines to show them.
	Directions string
	// Credential is what the credential is, as the user is told it: "an API key for openai".
	Credential string
	// Prefix starts every credential, and Rest matches all that follows it. A nil Rest takes one or more letters, digits, - and _.
	Prefix string
	Rest   *regexp.Regexp
	// Mistakes are credentials of another kind that Prefix and Rest would let through.
	Mistakes []Mistake
}

// Mistake is a credential of the wrong kind, told apart by how it starts.
type Mistake struct {
	Prefix string
	// Why tells the user what they pasted instead.
	Why string
}

// Check says why credential is not one the provider takes, and is nil when it is. It never repeats the credential.
func (p Provider) Check(credential Secret) error {
	value := credential.Reveal()
	for _, mistake := range p.Mistakes {
		if strings.HasPrefix(value, mistake.Prefix) {
			return errors.New(mistake.Why)
		}
	}
	pattern := p.Rest
	if pattern == nil {
		pattern = keyRest
	}
	rest, found := strings.CutPrefix(value, p.Prefix)
	if !found || !pattern.MatchString(rest) {
		return fmt.Errorf("it is not %s, which starts with %s and holds only letters, digits, - and _", p.Credential, p.Prefix)
	}
	return nil
}

// HarnessIDs is the ID of each harness, in order.
func HarnessIDs(harnesses []Harness) []string {
	ids := make([]string, 0, len(harnesses))
	for _, h := range harnesses {
		ids = append(ids, h.ID())
	}
	return ids
}

// ProviderIDs is the ID of each of harness's providers.
func ProviderIDs(harness Harness) []string {
	var ids []string
	for _, p := range harness.Providers() {
		ids = append(ids, p.ID)
	}
	return ids
}

// FindProvider returns harness's provider with the ID id.
func FindProvider(harness Harness, id string) (Provider, bool) {
	for _, p := range harness.Providers() {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// LoginAccount names the Keychain entry that holds a harness's login to one provider.
func LoginAccount(harness, provider string) string {
	return harness + "." + provider
}
