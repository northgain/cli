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

// missing says what of the identity this Mac's git config lacks, which an agent that clones a repo cannot commit without, and is nil when it lacks nothing.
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
		Summary:  "Git on this Mac has no " + strings.Join(keys, " or ") + ", which the agent commits with",
		Detail:   "an agent that clones a repo commits with the name and email of this Mac's global git config",
		Fix:      strings.Join(fixes, ", then "),
	}
}
