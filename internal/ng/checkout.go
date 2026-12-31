package ng

import (
	"cmp"
	"maps"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
)

// MostNgFile is the largest file ng check and ng service read from a .ng folder, in bytes. Every file ng reads there is settings or a short script.
const MostNgFile = 1 << 20

// NgFolder is the folder that holds an app's or a repo's settings for ng.
const NgFolder = ".ng"

// FinderFile is the file Finder leaves in a folder it opened, never one of the user's.
const FinderFile = ".DS_Store"

const (
	servicesGroup     = "Services"
	trackersGroup     = "Trackers"
	trackerFilesGroup = "Tracker files"
	checkoutsGroup    = "Checkouts"
	unreadGroup       = "Not read"
)

// SkipsFolder reports whether ng check and ng service leave out a folder, by its path from where it runs, and all below it, as ng start does for app.toml files:
// a hidden folder other than .ng, or one of a project's dependencies. It reads every folder inside a .ng, whose folders may be named anything ng reads, such as the tracker vendor.
func SkipsFolder(folder string) bool {
	if folder == "." || UnderNg(folder) {
		return false
	}
	name := pathpkg.Base(folder)
	switch name {
	case NgFolder:
		return false
	// These hold the code a project downloads, never an app of its own.
	case "node_modules", "vendor", "bower_components", "__pycache__":
		return true
	}
	return strings.HasPrefix(name, ".")
}

// inSkippedFolder reports whether SkipsFolder leaves out a folder the file at path is in, by its path from the repo's root.
func inSkippedFolder(path string) bool {
	for folder := pathpkg.Dir(path); folder != "."; folder = pathpkg.Dir(folder) {
		if SkipsFolder(folder) {
			return true
		}
	}
	return false
}

// UnderNg reports whether a path, with slashes, is inside a .ng folder.
func UnderNg(path string) bool {
	folders := strings.Split(path, "/")
	return slices.Contains(folders[:len(folders)-1], NgFolder)
}

// InNg reports whether a path, with slashes, is a .ng folder or inside one.
func InNg(path string) bool {
	return UnderNg(path) || pathpkg.Base(path) == NgFolder
}

// RepoFiles is files read from one repo: its mirror, or a checkout of it on this Mac.
// For a checkout, Repo.Name is the checkout's folder from where ng check runs, "." for that folder itself.
type RepoFiles struct {
	Repo  Repo
	Files []RepoFile
}

// CheckoutsFound is what ng check read below the folder it runs in: every file of every .ng, by the checkout it is in, and each place it could not read.
type CheckoutsFound struct {
	// Checkouts are each the nearest folder holding .git, or the folder ng check runs in, which holds every file in no checkout below it.
	// One with no file read is listed when a place in a .ng of it could not be.
	Checkouts []CheckoutFiles
	Unread    []Unread
}

// CheckoutFiles is the files of one checkout.
type CheckoutFiles struct {
	RepoFiles
	// Top is the folder that holds the checkout's .git. The folder ng check runs in may be below its own, and it is empty when that is in no clone.
	Top string
}

// Unread is a place in a checkout that ng check could not read, and why.
type Unread struct {
	Repo Repo
	// Path is from the checkout's folder.
	Path string
	Why  string
}

// InNg reports whether the place is a .ng folder or inside one, the checkout's own folder included.
func (u Unread) InNg() bool {
	return InNg(pathpkg.Join(u.Repo.Name, u.Path))
}

// Where names the place to the user.
func (u Unread) Where() string {
	return u.Repo.FileWhere(u.Path)
}

// CheckoutSnapshot is what ng check found: each checkout, and each place it could not read.
type CheckoutSnapshot struct {
	Checkouts []CheckoutChecked
	Unread    []Unread
}

// CheckoutChecked is one checkout as ng check read it, or a service's start, which reads no tracker file.
type CheckoutChecked struct {
	CheckoutFiles
	// Services are the copies of services it holds, each read as ng service start reads it.
	Services []ServiceRead
	// Trackers are its tracker files with their prefixes. TrackerProblem says why they could not be read, and is empty when they could.
	Trackers       []TrackerFile
	TrackerProblem string
	// Origin is the repo it was cloned from, read only for a clone that holds tracker files, or a service, or may hide one.
	// It is nil when there is none ng can read, which leaves the checkout a repo of its own, and OriginProblem says why when git could not tell.
	Origin        *Repo
	OriginProblem string
}

// mayHoldServices reports whether the checkout holds a copy of a service, or one of unread is a place in a .ng of it, which may hide one.
func (c CheckoutChecked) mayHoldServices(unread []Unread) bool {
	return len(c.Services) > 0 || slices.ContainsFunc(unread, func(u Unread) bool { return u.Repo.Name == c.Repo.Name && u.InNg() })
}

// NeedsOrigin reports whether what the checkout holds depends on its repo. A folder in no clone is nothing git can place.
func (c CheckoutChecked) NeedsOrigin(unread []Unread) bool {
	return c.Top != "" && (len(c.Trackers) > 0 || c.mayHoldServices(unread))
}

// Placed is the checkout with what git said of its origin, or why git could not tell.
func (c CheckoutChecked) Placed(origin string, err error) CheckoutChecked {
	if err != nil {
		c.OriginProblem = err.Error()
		return c
	}
	c.Origin = OriginRepo(origin)
	return c
}

// Unplaced warns that git could not tell the checkout's repo, and is nil when it could or was not asked.
func (c CheckoutChecked) Unplaced() *Diagnostic {
	if c.OriginProblem == "" {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonCheckFailed,
		Summary:  "ng could not tell which repo " + c.Repo.FileWhere("") + " was cloned from, so it counts it as a repo of its own",
		Detail:   Printable(c.OriginProblem),
	}
}

// RepoServices is what the checkouts of one repo hold of its services, the copies a start compares: each repo has services of its own.
type RepoServices struct {
	// Origin is nil for a checkout ng cannot name the repo of, which is a repo of its own.
	Origin *Repo
	Reads  []ServiceRead
	Unread []Unread
	named  string
}

// ServicesByRepo groups what checkouts hold of services, and the places of them not read, by repo, in the order the checkouts are in.
func ServicesByRepo(checkouts []CheckoutChecked, unread []Unread) []RepoServices {
	var repos []RepoServices
	for _, c := range checkouts {
		if !c.mayHoldServices(unread) {
			continue
		}
		at := -1
		if c.Origin != nil {
			at = servicesOf(repos, *c.Origin)
		}
		if at < 0 {
			at = len(repos)
			named := c.Repo.FileWhere("")
			if c.Origin != nil {
				named = c.Origin.Name
			}
			repos = append(repos, RepoServices{Origin: c.Origin, named: named})
		}
		repos[at].Reads = append(repos[at].Reads, c.Services...)
		for _, u := range unread {
			if u.Repo.Name == c.Repo.Name {
				repos[at].Unread = append(repos[at].Unread, u)
			}
		}
	}
	return repos
}

func servicesOf(repos []RepoServices, repo Repo) int {
	return slices.IndexFunc(repos, func(r RepoServices) bool { return r.Origin != nil && r.Origin.Is(repo) })
}

// ServicesOf is what repos hold of repo's services, and nothing when no checkout is of it.
func ServicesOf(repos []RepoServices, repo Repo) RepoServices {
	if at := servicesOf(repos, repo); at >= 0 {
		return repos[at]
	}
	return RepoServices{}
}

// CheckCheckouts is ng check's checklist: a line for each service and each prefix, and a warning for each place it could not read.
func CheckCheckouts(found CheckoutSnapshot) []Check {
	checks := checkServiceCopies(found)
	checks = append(checks, checkTrackerPrefixes(found.Checkouts)...)
	return append(checks, checkUnread(found.Unread)...)
}

// outsideNg names, as one line, the places ng check could not read that are no .ng and in none.
const outsideNg = "outside every " + NgFolder

// checkUnread warns of each place ng check could not read in or as a .ng, and of the rest in one line, since a broad folder such as ~ holds many it may not read.
func checkUnread(unread []Unread) []Check {
	var checks []Check
	var elsewhere []Unread
	for _, u := range unread {
		if !u.InNg() {
			elsewhere = append(elsewhere, u)
			continue
		}
		where := u.Where()
		checks = append(checks, Check{Name: where, Group: unreadGroup, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityWarning,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not read " + where + ", so it checked nothing in it",
			Detail:   Printable(u.Why),
		}})
	}
	if len(elsewhere) == 0 {
		return checks
	}
	places, which := "a place", "it is "
	if len(elsewhere) > 1 {
		places, which = strconv.Itoa(len(elsewhere))+" places", "the first is "
	}
	return append(checks, Check{Name: outsideNg, Group: unreadGroup, State: CheckBroken, Diagnostic: Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonCheckFailed,
		Summary:  "ng could not read " + places + " " + outsideNg + ", so it checked nothing there",
		Detail:   which + elsewhere[0].Where() + ": " + Printable(elsewhere[0].Why),
	}})
}

// checkServiceCopies is a line for each service of each repo, naming the repo only when two define a service of the name.
func checkServiceCopies(found CheckoutSnapshot) []Check {
	type line struct {
		name, repo string
		refused    *Diagnostic
	}
	var lines []line
	defining := map[string]int{}
	for _, repo := range ServicesByRepo(found.Checkouts, found.Unread) {
		for _, c := range serviceCopies(repo.Reads) {
			lines = append(lines, line{name: c.name, repo: repo.named, refused: c.refusal(repo.Unread)})
			defining[c.name]++
		}
	}
	if len(lines) == 0 {
		return []Check{{Name: servicesGroup, State: CheckOK}}
	}
	slices.SortFunc(lines, func(a, b line) int { return cmp.Or(strings.Compare(a.name, b.name), strings.Compare(a.repo, b.repo)) })
	checks := make([]Check, 0, len(lines))
	for _, l := range lines {
		check := Check{Name: Printable(l.name), Group: servicesGroup, State: CheckOK}
		if defining[l.name] > 1 {
			check.Name += " of " + l.repo
		}
		if l.refused != nil {
			check.State, check.Diagnostic = CheckBroken, *l.refused
		}
		checks = append(checks, check)
	}
	return checks
}

func checkTrackerPrefixes(checkouts []CheckoutChecked) []Check {
	var checks []Check
	for _, c := range checkouts {
		where := c.Repo.FileWhere("")
		if c.TrackerProblem != "" {
			checks = append(checks, Check{Name: where, Group: trackerFilesGroup, State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "the tracker files in " + where + " cannot be read",
				Detail:   Printable(c.TrackerProblem),
			}})
		}
		if unplaced := c.Unplaced(); unplaced != nil {
			checks = append(checks, Check{Name: where, Group: checkoutsGroup, State: CheckBroken, Diagnostic: *unplaced})
		}
	}
	index := IndexTrackers(oneCheckoutEach(checkouts))
	prefixes := slices.AppendSeq(slices.Collect(maps.Keys(index.Winners)), maps.Keys(index.Clashes))
	slices.Sort(prefixes)
	for _, prefix := range prefixes {
		check := Check{Name: prefix, Group: trackersGroup, State: CheckOK}
		if clash, ok := index.Clashes[prefix]; ok {
			check.State, check.Diagnostic = CheckBroken, clash
		}
		checks = append(checks, check)
	}
	if len(checks) == 0 {
		checks = append(checks, Check{Name: trackersGroup, State: CheckOK})
	}
	return checks
}

// unreadIn names each place not read that may hide a copy of c's service or a file it compares: its service.toml or ng-service, the folder itself,
// or a .ng or its services folder, which may hide a copy of any service, so it counts only once c has a copy.
func unreadIn(c serviceCopy, unread []Unread) []string {
	var hiding []string
	hasCopy := len(c.alike)+len(c.unusable) > 0
	for _, u := range unread {
		_, name, inside, inFolder := serviceFileOf(u.Path)
		inFolder = inFolder && (inside == ServiceSettingsName || inside == ServiceScriptName)
		_, folderName, folderInside, isFolder := serviceFileOf(u.Path + "/" + ServiceSettingsName)
		isFolder = isFolder && folderInside == ServiceSettingsName
		above := hasCopy && (pathpkg.Base(u.Path) == NgFolder || u.Path == repoServicesDir || strings.HasSuffix(u.Path, "/"+repoServicesDir))
		if inFolder && name == c.name || isFolder && folderName == c.name || above {
			hiding = append(hiding, u.Where()+" ("+Printable(u.Why)+")")
		}
	}
	return hiding
}

// oneCheckoutEach keeps the tracker files of the first checkout of each repo by folder, among those that hold any, since ng start reads one copy of a repo.
// So a second clone or a worktree never clashes with the first.
func oneCheckoutEach(checkouts []CheckoutChecked) []TrackerFile {
	checkouts = slices.Clone(checkouts)
	slices.SortFunc(checkouts, func(a, b CheckoutChecked) int { return strings.Compare(a.Repo.Name, b.Repo.Name) })
	var seen []Repo
	var kept []TrackerFile
	for _, c := range checkouts {
		if c.Origin != nil {
			if _, again := FindRepo(seen, *c.Origin); again {
				continue
			}
			seen = append(seen, *c.Origin)
		}
		kept = append(kept, c.Trackers...)
	}
	return kept
}
