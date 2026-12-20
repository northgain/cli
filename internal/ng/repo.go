package ng

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	repoHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	repoUser = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	repoPort = regexp.MustCompile(`^[0-9]+$`)
	// repoPart is one folder of a repo's path. It cannot start with a dot, so no part climbs out of the mirrors' directory.
	repoPart = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
)

var errNotARepoAddress = errors.New("must be an https or ssh address that names a host and a path, such as https://github.com/northgain/cli")

// Repo is a git repo agents work on.
type Repo struct {
	// URL is the address it is cloned from, as the user gave it.
	URL string
	// Name is its host and path, such as github.com/northgain/cli, the same whichever address names it.
	Name string
}

// ParseRepo reads a repo's address: an https or ssh URL, or an ssh address such as git@github.com:northgain/cli.git.
// Every part is checked, so the address is safe to show as a command the user can copy.
func ParseRepo(address string) (Repo, error) {
	if err := CheckAddress(address); err != nil {
		return Repo{}, err
	}
	host, path, ok := splitAddress(address)
	if !ok {
		return Repo{}, errNotARepoAddress
	}
	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if !repoHost.MatchString(host) || slices.ContainsFunc(parts, func(part string) bool { return !repoPart.MatchString(part) }) {
		return Repo{}, errNotARepoAddress
	}
	return Repo{URL: address, Name: host + "/" + path}, nil
}

// splitAddress returns the host and path of a URL, or of an ssh address in git's user@host:path form.
func splitAddress(address string) (host, path string, ok bool) {
	scheme, rest, isURL := strings.Cut(address, "://")
	if isURL {
		if scheme != "https" && scheme != "ssh" {
			return "", "", false
		}
		authority, path, _ := strings.Cut(rest, "/")
		user, hostPort, hasUser := strings.Cut(authority, "@")
		if !hasUser {
			hostPort = user
		} else if !repoUser.MatchString(user) {
			return "", "", false
		}
		host, port, hasPort := strings.Cut(hostPort, ":")
		if hasPort && !repoPort.MatchString(port) {
			return "", "", false
		}
		return host, path, true
	}
	hostPart, path, isSSH := strings.Cut(address, ":")
	if !isSSH || strings.Contains(hostPart, "/") {
		return "", "", false
	}
	if user, host, hasUser := strings.Cut(hostPart, "@"); hasUser {
		if !repoUser.MatchString(user) {
			return "", "", false
		}
		hostPart = host
	}
	return hostPart, path, true
}

// Mirror is where the repo's mirror lives among the mirrors kept in dir.
func (r Repo) Mirror(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(r.Name)+".git")
}

// MirrorFound is what is at a repo's mirror.
type MirrorFound struct {
	Dir string
	// Occupied means something is at Dir.
	Occupied bool
	// Origin is the address the mirror was made from, and is empty when what is at Dir is no mirror.
	Origin string
	// Problem says why ng could not look, and is empty when it could.
	Problem string
}

// RepoFound is a repo the config file lists, and what is at its mirror.
type RepoFound struct {
	Repo   Repo
	Mirror MirrorFound
}

// MirrorState is where a repo's mirror stands.
type MirrorState string

// The states a mirror can be in, in the words ng shows them in.
const (
	MirrorReady   MirrorState = "mirrored"
	MirrorMissing MirrorState = "missing"
	// MirrorForeign means something other than a mirror of the repo is where its mirror goes.
	MirrorForeign MirrorState = "not a mirror"
	// MirrorUnknown means ng could not look, so nothing is known about it.
	MirrorUnknown MirrorState = "unknown"
)

// State says where the repo's mirror stands. A mirror made from another address of the same repo is its mirror.
func (r RepoFound) State() MirrorState {
	switch {
	case r.Mirror.Problem != "":
		return MirrorUnknown
	case !r.Mirror.Occupied:
		return MirrorMissing
	}
	origin, err := ParseRepo(r.Mirror.Origin)
	if err != nil || origin.Name != r.Repo.Name {
		return MirrorForeign
	}
	return MirrorReady
}

// RepoAction is one change adding a repo makes.
type RepoAction string

// The changes adding a repo makes, in the order it makes them.
const (
	// MirrorRepo makes the repo's mirror.
	MirrorRepo RepoAction = "mirror-repo"
	// FetchRepo brings the repo's mirror up to date.
	FetchRepo RepoAction = "fetch-repo"
	// ListRepo adds the repo to the config file.
	ListRepo RepoAction = "list-repo"
)

// PlanRepoAdd mirrors a repo that has no mirror and fetches one that has, then lists it when the config file does not.
// The mirror comes first, so a repo that cannot be mirrored is never listed.
// Something else where the mirror goes refuses the add, and nothing changes.
func PlanRepoAdd(found RepoFound, listed bool) ([]RepoAction, []Diagnostic) {
	var actions []RepoAction
	switch found.State() {
	case MirrorMissing:
		actions = append(actions, MirrorRepo)
	case MirrorReady:
		actions = append(actions, FetchRepo)
	case MirrorForeign:
		return nil, []Diagnostic{foreignMirror(found)}
	default:
		return nil, []Diagnostic{uncheckedMirror(found)}
	}
	if !listed {
		actions = append(actions, ListRepo)
	}
	return actions, nil
}

// foreignMirror says something other than the repo's mirror is where its mirror goes. ng never removes it, so there is no fix.
func foreignMirror(found RepoFound) Diagnostic {
	detail := "it is not a mirror with an origin"
	if found.Mirror.Origin != "" {
		detail = "it is a mirror of " + WithoutCredentials(found.Mirror.Origin)
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  found.Mirror.Dir + " is not a mirror of " + found.Repo.Name,
		Detail:   detail,
	}
}

// uncheckedMirror says ng could not look at the repo's mirror. ng does not know what is wrong, so there is no fix.
func uncheckedMirror(found RepoFound) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonCheckFailed,
		Summary:  "ng could not check the mirror of " + found.Repo.Name,
		Detail:   found.Mirror.Problem,
	}
}

// missingMirror says the repo has no mirror. Adding it again makes one.
func missingMirror(found RepoFound) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  found.Repo.Name + " has no mirror",
		Detail:   found.Mirror.Dir + ": not found",
		Fix:      "ng repo add " + found.Repo.URL,
	}
}
