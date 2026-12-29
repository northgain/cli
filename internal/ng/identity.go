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

// complete reports whether the identity has both a name and an email.
func (i GitIdentity) complete() bool {
	return i.Name != "" && i.Email != ""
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

// missing says what of the identity neither config.toml nor this Mac's git config gave, which an agent that clones a repo cannot commit without, and is nil when it lacks nothing.
func (i GitIdentity) missing() *Diagnostic {
	var keys, fixes []string
	if i.Name == "" {
		keys, fixes = append(keys, GitNameKey), append(fixes, "git config --global "+GitNameKey+` "Your Name"`)
	}
	if i.Email == "" {
		keys, fixes = append(keys, GitEmailKey), append(fixes, "git config --global "+GitEmailKey+" you@example.com")
	}
	if len(keys) == 0 {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  "Neither config.toml nor git on this Mac has a " + strings.Join(keys, " or ") + " for the agent to commit with",
		Detail:   "an agent that clones a repo commits with the name and email of the [git] table of config.toml, and of this Mac's global git config for any it leaves out",
		Fix:      strings.Join(fixes, " && "),
	}
}
