package ng

import "strings"

// GitNameKey and GitEmailKey are the keys of git's config that name who made a commit.
const (
	GitNameKey  = "user.name"
	GitEmailKey = "user.email"
)

// GitIdentity is the name and email git records on a commit.
type GitIdentity struct {
	Name  string
	Email string
}

// String is the identity as git shows it on a commit.
func (i GitIdentity) String() string {
	return i.Name + " <" + i.Email + ">"
}

// IsGitIdentityText reports whether text may be a name or email an agent commits with, which ng shows on every start.
func IsGitIdentityText(text string) bool {
	return !hasControl(text)
}

// or is the identity with what it leaves empty taken from fallback.
func (i GitIdentity) or(fallback GitIdentity) GitIdentity {
	if i.Name == "" {
		i.Name = fallback.Name
	}
	if i.Email == "" {
		i.Email = fallback.Email
	}
	return i
}

// gitIdentityField is one half of an identity, under its key in config.toml's [git] table and in git's config.
type gitIdentityField struct {
	value, configKey, gitKey, example string
}

func (i GitIdentity) fields() []gitIdentityField {
	return []gitIdentityField{
		{value: i.Name, configKey: "name", gitKey: GitNameKey, example: `"Your Name"`},
		{value: i.Email, configKey: "email", gitKey: GitEmailKey, example: "you@example.com"},
	}
}

// refused is why a start's agent cannot commit with the identity, and is nil when it can.
// A value with a control character can only be this Mac's, since config.toml is checked as it is read.
func (i GitIdentity) refused() *Diagnostic {
	var configKeys, gitKeys, fixes []string
	for _, field := range i.fields() {
		fix := "git config --global " + field.gitKey + " " + field.example
		switch {
		case field.value != "" && !IsGitIdentityText(field.value):
			return &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "Git on this Mac has a " + field.gitKey + " with a control character, which the agent cannot commit with",
				Detail:   "an agent commits with one line of text, which ng shows on every start",
				Fix:      fix + ", or set " + field.configKey + " under [git] in config.toml",
			}
		case field.value == "":
			configKeys, gitKeys, fixes = append(configKeys, field.configKey), append(gitKeys, field.gitKey), append(fixes, fix)
		}
	}
	if len(fixes) == 0 {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary: "Neither config.toml's [git] " + strings.Join(configKeys, " or ") +
			" nor git's " + strings.Join(gitKeys, " or ") + " on this Mac is set, which the agent commits with",
		Detail: "an agent that clones a repo commits with the name and email of the [git] table of config.toml, and of this Mac's global git config for any it leaves out",
		Fix:    strings.Join(fixes, " && ") + ", or set " + strings.Join(configKeys, " and ") + " under [git] in config.toml",
	}
}
