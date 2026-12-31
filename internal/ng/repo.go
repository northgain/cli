package ng

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	repoHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	repoUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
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
	// Site is the https address of the server it is on, such as https://github.com, which an agent fetches it from with the user's gh token.
	// An https address's own port is kept; an ssh address's port is ssh's, so the https default is used.
	Site string
}

// ParseRepo reads a repo's address: an https or ssh URL, or an ssh address such as git@github.com:northgain/cli.git.
// Every part is checked, so the address is safe to show as a command the user can copy.
func ParseRepo(address string) (Repo, error) {
	if err := CheckAddress(address); err != nil {
		return Repo{}, err
	}
	parts, ok := splitAddress(address)
	if !ok {
		return Repo{}, errNotARepoAddress
	}
	host := strings.ToLower(parts.host)
	repoPath := strings.TrimSuffix(strings.Trim(parts.path, "/"), ".git")
	folders := strings.Split(repoPath, "/")
	// A folder ending .git would hold another repo's mirror inside it.
	unusable := func(part string) bool { return !repoPart.MatchString(part) || strings.HasSuffix(part, ".git") }
	if !repoHost.MatchString(host) || slices.ContainsFunc(folders, unusable) {
		return Repo{}, errNotARepoAddress
	}
	site := "https://" + host
	if parts.https && parts.port != "" {
		site += ":" + parts.port
	}
	return Repo{URL: address, Name: host + "/" + repoPath, Site: site}, nil
}

// OriginRepo is the repo a checkout's origin names, without any password or token in it, or nil when it names none, such as a path on this Mac.
func OriginRepo(origin string) *Repo {
	repo, err := ParseRepo(WithoutCredentials(origin))
	if err != nil {
		return nil
	}
	return &repo
}

// addressParts is what an address names: the host, the port when it gives one, and the path.
type addressParts struct {
	host, port, path string
	https            bool
}

// splitAddress reads a URL, or an ssh address in git's user@host:path form.
func splitAddress(address string) (addressParts, bool) {
	scheme, rest, isURL := strings.Cut(address, "://")
	if isURL {
		if scheme != "https" && scheme != "ssh" {
			return addressParts{}, false
		}
		authority, path, _ := strings.Cut(rest, "/")
		user, hostPort, hasUser := strings.Cut(authority, "@")
		if !hasUser {
			hostPort = user
		} else if !repoUser.MatchString(user) {
			return addressParts{}, false
		}
		host, port, hasPort := strings.Cut(hostPort, ":")
		if hasPort && !repoPort.MatchString(port) {
			return addressParts{}, false
		}
		return addressParts{host: host, port: port, path: path, https: scheme == "https"}, true
	}
	hostPart, path, isSSH := strings.Cut(address, ":")
	if !isSSH || strings.Contains(hostPart, "/") {
		return addressParts{}, false
	}
	if user, host, hasUser := strings.Cut(hostPart, "@"); hasUser {
		if !repoUser.MatchString(user) {
			return addressParts{}, false
		}
		hostPart = host
	}
	return addressParts{host: hostPart, path: path}, true
}

// RepoFile is one file read from a repo.
type RepoFile struct {
	// Path is where it is, from the repo's root, with slashes.
	Path string
	Data []byte
}

// MostRepoFile is the largest file ng reads where it looks for one by its name or a pattern, in bytes, so a repo cannot make it hold a large one.
const MostRepoFile = 64 << 10

// MostRepoTOML is the largest settings file of a repo ng decodes, in bytes. The decoder's memory grows with the square of a key's dotted parts, so 64 KiB could take gigabytes.
const MostRepoTOML = 4 << 10

// FilesRead is what pathspecs matched in a repo: the files read, and the path of each match that was not, for the caller to refuse or pass over.
type FilesRead struct {
	Files []RepoFile
	// NotFiles are links and submodules, and TooLarge the files larger than MostRepoFile.
	NotFiles []string
	TooLarge []string
}

// UnreadFile is a file pathspecs matched that was not read, and why.
type UnreadFile struct {
	Path string
	Why  error
}

// Unread is every match that was not read. most is the most bytes the caller takes, which a file too large is told.
func (r FilesRead) Unread(most int) []UnreadFile {
	unread := make([]UnreadFile, 0, len(r.NotFiles)+len(r.TooLarge))
	for _, path := range r.NotFiles {
		unread = append(unread, UnreadFile{Path: path, Why: NotAFile(path)})
	}
	for _, path := range r.TooLarge {
		unread = append(unread, UnreadFile{Path: path, Why: FileTooLarge(path, most)})
	}
	return unread
}

// FileTooLarge refuses a file of a repo larger than most bytes.
func FileTooLarge(path string, most int) error {
	return fmt.Errorf("%s: larger than %d bytes", path, most)
}

// LiteralPathspec is a pathspec git matches against path alone, so a character in it that git reads as a wildcard matches only itself.
func LiteralPathspec(path string) string {
	return ":(literal)" + path
}

// FileWhere names a file of the repo to the user, by its path from the repo's root.
// A repo's folders can hold any character, and one that drives the terminal must not reach it.
func (r Repo) FileWhere(path string) string {
	return Printable(r.Name + "/" + path)
}

// unusableFile refuses the file of the repo at path, which only its default branch can mend.
func (r Repo) unusableFile(path string, why error) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot use " + r.FileWhere(path),
		Detail:   Printable(why.Error()),
		Fix:      "correct it on the default branch of " + Printable(r.Name),
	}
}

// Host is the host the repo is on, such as github.com.
func (r Repo) Host() string {
	host, _, _ := strings.Cut(r.Name, "/")
	return host
}

// Path is the repo's name on its host, such as northgain/cli.
func (r Repo) Path() string {
	_, path, _ := strings.Cut(r.Name, "/")
	return path
}

func (r Repo) short() string { return path.Base(r.Name) }

// shortened reports whether the user may mean r by name, which is not its whole name: its last part, its path on its host, or its address.
func (r Repo) shortened(name string) bool {
	return strings.EqualFold(name, r.short()) || strings.EqualFold(name, r.Path()) || SameRepo(name, r.URL)
}

// repoNames lists the repos for the user, or says there are none.
func repoNames(repos []Repo) string {
	if len(repos) == 0 {
		return "none"
	}
	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.Name)
	}
	return strings.Join(names, ", ")
}

// Remote is the https address an agent fetches and pushes the repo at, signed in with the user's gh token.
func (r Repo) Remote() string {
	return r.Site + "/" + r.Path() + ".git"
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

// NoMirrorsDir is why ng cannot look at any mirror on a Mac whose home directory it does not know.
const NoMirrorsDir = "the home directory is not known, so ng has nowhere to keep the mirrors"

// FoundMirror is what a look at repo's mirror in mirrorsDir found, from what git said was at it.
// lookErr is why git could not look; an empty mirrorsDir means ng could not look at all.
func FoundMirror(repo Repo, mirrorsDir, origin string, occupied bool, lookErr error) RepoFound {
	found := RepoFound{Repo: repo}
	switch {
	case mirrorsDir == "":
		found.Mirror.Problem = NoMirrorsDir
		return found
	case lookErr != nil:
		found.Mirror.Problem = lookErr.Error()
	}
	found.Mirror.Dir, found.Mirror.Origin, found.Mirror.Occupied = repo.Mirror(mirrorsDir), origin, occupied
	return found
}

// Unready says why the mirror cannot be read from, in setup's words, and is nil for a mirror that can.
func (r RepoFound) Unready() *Diagnostic {
	if r.State() == MirrorReady {
		return nil
	}
	// What git said of the mirror's folder is shown in a start, which keeps it from driving the terminal.
	refused := r.check().Diagnostic
	refused.Summary, refused.Detail = Printable(refused.Summary), Printable(refused.Detail)
	return &refused
}

// RepoFound is a repo the config file lists, and what is at its mirror.
type RepoFound struct {
	Repo   Repo
	Mirror MirrorFound
	// Mirrored means this run of setup made the mirror, and MirrorFailed is why it could not, empty when it did not try.
	Mirrored     bool
	MirrorFailed string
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
func (r Repo) Is(other Repo) bool { return r.Compare(other) == 0 }

// Compare orders repos by name, with 0 for one repo however its name is written.
func (r Repo) Compare(other Repo) int {
	return strings.Compare(strings.ToLower(r.Name), strings.ToLower(other.Name))
}

// SameRepo reports whether two git addresses name one repo: by the repo each names when ng can read both, else by their text,
// so an address ng does not name, such as a path on this Mac, still matches itself.
func SameRepo(a, b string) bool {
	repoA, errA := ParseRepo(a)
	repoB, errB := ParseRepo(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return repoA.Is(repoB)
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

// Action is what setup does about the mirror by itself: it makes a missing one, unless this run already failed to.
func (r RepoFound) Action() (action SetupAction, needed bool) {
	if r.State() == mirrorMissing && r.MirrorFailed == "" {
		return MakeMirror, true
	}
	return "", false
}

// check is the setup check of the repo's mirror.
func (r RepoFound) check() Check {
	check := Check{Name: r.Repo.Name, Group: reposGroup, State: CheckOK}
	switch state := r.State(); state {
	case MirrorReady:
		if r.Mirrored {
			check.Wrote = r.Mirror.Dir
		}
		return check
	case mirrorMissing:
		check.State = CheckMissing
		if r.MirrorFailed != "" {
			// ng does not know why git failed, so there is no fix.
			check.Diagnostic = Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "ng could not mirror " + r.Repo.Name,
				Detail:   r.MirrorFailed,
			}
			return check
		}
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  r.Repo.Name + " has no mirror",
			Detail:   r.Mirror.Dir + ": not found",
			Fix:      "ng setup",
		}
		return check
	case mirrorForeign:
		check.State, check.Diagnostic = CheckBroken, NotACopy(r.Mirror.Dir, CopyMirror, r.Repo.Name, r.Mirror.Origin)
		return check
	case mirrorUnknown:
		// ng does not know what is wrong, so there is no fix.
		check.State, check.Diagnostic = CheckBroken, Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the mirror of " + r.Repo.Name,
			Detail:   r.Mirror.Problem,
		}
		return check
	default:
		panic(fmt.Sprintf("repo: no check for mirror state %q", state))
	}
}

// Copy is a kind of copy of a git repo ng keeps.
type Copy string

// The copies ng keeps: the brain's clone, with a checkout, and each repo's mirror, with none.
const (
	CopyClone  Copy = "clone"
	CopyMirror Copy = "mirror"
)

// NotACopy says what is at dir is not the copy wanted of repo.
// Origin is where what is there came from, empty when it is no copy. ng never removes it, so there is no fix.
func NotACopy(dir string, kind Copy, repo, origin string) Diagnostic {
	detail := "it is not a " + string(kind) + " with an origin"
	if origin != "" {
		detail = "it is a " + string(kind) + " of " + WithoutCredentials(origin)
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  dir + " is not a " + string(kind) + " of " + repo,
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
// Anything else in the way of the mirror refuses the add with the setup check's diagnostic, and nothing changes.
func PlanRepoAdd(found RepoFound, listed bool) ([]RepoAction, []Diagnostic) {
	var actions []RepoAction
	switch found.State() {
	case mirrorMissing:
		actions = append(actions, MirrorRepo)
	case MirrorReady:
		actions = append(actions, FetchRepo)
	default:
		return nil, []Diagnostic{found.check().Diagnostic}
	}
	if !listed {
		actions = append(actions, ListRepo)
	}
	return actions, nil
}

// inNgFolder splits path at dir, a folder of an app's .ng such as .ng/trackers, into the app's folder, empty for the root's, and the path inside dir.
// It reports false for a path outside every such folder.
func inNgFolder(path, dir string) (app, inside string, ok bool) {
	// The folder is the last one in the path, since an app may sit below a folder of that name.
	at := strings.LastIndex(path, dir+"/")
	if at < 0 {
		return "", "", false
	}
	app = path[:at]
	if app != "" && !strings.HasSuffix(app, "/") {
		return "", "", false
	}
	return app, path[at+len(dir)+1:], true
}
