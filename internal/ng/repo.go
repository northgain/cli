package ng

import (
	"errors"
	"fmt"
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
	// A folder ending .git would hold another repo's mirror inside it.
	unusable := func(part string) bool { return !repoPart.MatchString(part) || strings.HasSuffix(part, ".git") }
	if !repoHost.MatchString(host) || slices.ContainsFunc(parts, unusable) {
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

// The states a mirror can be in. Only a mirror that is there is ready to clone from.
const (
	MirrorReady   MirrorState = "mirrored"
	mirrorMissing MirrorState = "missing"
	// mirrorForeign means something other than a mirror of the repo is where its mirror goes.
	mirrorForeign MirrorState = "foreign"
	// mirrorUnknown means ng could not look, so nothing is known about it.
	mirrorUnknown MirrorState = "unknown"
)

// Words is how the mirror stands, in the words ng shows it in.
func (m MirrorState) Words() string {
	if m == mirrorForeign {
		return "not a mirror"
	}
	return string(m)
}

// Is reports whether r and other are one repo. Capitals are ignored, as GitHub and the Mac's disk ignore them.
func (r Repo) Is(other Repo) bool {
	return strings.EqualFold(r.Name, other.Name)
}

// FindRepo returns the repo in repos that is repo, by any of its addresses.
func FindRepo(repos []Repo, repo Repo) (Repo, bool) {
	i := slices.IndexFunc(repos, repo.Is)
	if i < 0 {
		return Repo{}, false
	}
	return repos[i], true
}

// State says where the repo's mirror stands. A mirror made from another address of the same repo is its mirror.
func (r RepoFound) State() MirrorState {
	switch {
	case r.Mirror.Problem != "":
		return mirrorUnknown
	case !r.Mirror.Occupied:
		return mirrorMissing
	}
	origin, err := ParseRepo(r.Mirror.Origin)
	if err != nil || !origin.Is(r.Repo) {
		return mirrorForeign
	}
	return MirrorReady
}

// problem is what stands in the way of using the mirror, and false when it is ready.
func (r RepoFound) problem() (CheckState, Diagnostic, bool) {
	switch state := r.State(); state {
	case MirrorReady:
		return CheckOK, Diagnostic{}, false
	case mirrorMissing:
		return CheckMissing, Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  r.Repo.Name + " has no mirror",
			Detail:   r.Mirror.Dir + ": not found",
			Fix:      "ng repo add " + r.Repo.URL,
		}, true
	case mirrorForeign:
		return CheckBroken, NotACopy(r.Mirror.Dir, "mirror", r.Repo.Name, r.Mirror.Origin), true
	case mirrorUnknown:
		// ng does not know what is wrong, so there is no fix.
		return CheckBroken, Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the mirror of " + r.Repo.Name,
			Detail:   r.Mirror.Problem,
		}, true
	default:
		panic(fmt.Sprintf("repo: no problem for mirror state %q", state))
	}
}

// NotACopy says what is at dir is not a copy of repo, the kind of copy wanted, such as a clone or a mirror.
// Origin is where what is there came from, empty when it is no copy. ng never removes it, so there is no fix.
func NotACopy(dir, kind, repo, origin string) Diagnostic {
	detail := "it is not a " + kind + " with an origin"
	if origin != "" {
		detail = "it is a " + kind + " of " + WithoutCredentials(origin)
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  dir + " is not a " + kind + " of " + repo,
		Detail:   detail,
	}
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
// Anything else in the way of the mirror refuses the add, and nothing changes.
func PlanRepoAdd(found RepoFound, listed bool) ([]RepoAction, []Diagnostic) {
	var actions []RepoAction
	switch state, problem, stopped := found.problem(); {
	case state == CheckMissing:
		actions = append(actions, MirrorRepo)
	case stopped:
		return nil, []Diagnostic{problem}
	default:
		actions = append(actions, FetchRepo)
	}
	if !listed {
		actions = append(actions, ListRepo)
	}
	return actions, nil
}
