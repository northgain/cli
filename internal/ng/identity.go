package ng

import "strings"

// GitIdentity is the name and email git records on a commit.
type GitIdentity struct {
	Name  string
	Email string
}

// Missing says what of the identity this Mac's git config lacks, which an agent that clones a repo cannot commit without, and is nil when it lacks nothing.
func (i GitIdentity) Missing() *Diagnostic {
	var keys, fixes []string
	if i.Name == "" {
		keys, fixes = append(keys, "user.name"), append(fixes, `git config --global user.name "Your Name"`)
	}
	if i.Email == "" {
		keys, fixes = append(keys, "user.email"), append(fixes, "git config --global user.email you@example.com")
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
