package ng

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// MostNgFile is the largest file ng check reads from a .ng folder, in bytes. Every file ng reads there is settings or a short script.
const MostNgFile = 1 << 20

// NgFolder is the folder that holds an app's or a repo's settings for ng.
const NgFolder = ".ng"

// FinderFile is the file Finder leaves in a folder it opened, never one of the user's.
const FinderFile = ".DS_Store"

const (
	servicesGroup     = "Services"
	trackersGroup     = "Trackers"
	trackerFilesGroup = "Tracker files"
	unreadGroup       = "Not read"
)

// SkipsFolder reports whether ng check leaves out a folder, by its path from where it runs, and all below it:
// a hidden folder other than .ng, or one of a project's dependencies. It reads every folder inside a .ng, since a copy of a service is all of its files.
func SkipsFolder(folder string) bool {
	if folder == "." || UnderNg(folder) {
		return false
	}
	name := path.Base(folder)
	switch name {
	case NgFolder:
		return false
	// These hold the code a project downloads, never an app of its own.
	case "node_modules", "vendor", "bower_components", "__pycache__":
		return true
	}
	return strings.HasPrefix(name, ".")
}

// UnderNg reports whether a path, with slashes, is inside a .ng folder.
func UnderNg(path string) bool {
	folders := strings.Split(path, "/")
	return slices.Contains(folders[:len(folders)-1], NgFolder)
}

// RepoFiles is files read from one repo: its mirror, or a checkout of it on this Mac.
// For a checkout, Repo.Name is the checkout's folder from where ng check runs, "." for that folder itself, since ng check reads no remote.
type RepoFiles struct {
	Repo  Repo
	Files []RepoFile
}

// CheckoutsFound is what ng check read below the folder it runs in: every file of every .ng, by the checkout it is in, and each place it could not read.
type CheckoutsFound struct {
	// Checkouts are each the nearest folder holding .git, or the folder ng check runs in, which holds every file in no checkout below it.
	Checkouts []RepoFiles
	Unread    []Unread
}

// Unread is a place in a checkout that ng check could not read, and why.
type Unread struct {
	Repo Repo
	// Path is from the checkout's folder.
	Path string
	Why  string
}

// Where names the place to the user.
func (u Unread) Where() string {
	return u.Repo.FileWhere(u.Path)
}

// CheckoutSnapshot is what ng check found: the files, the tracker files among them with their prefixes, why a checkout's tracker files could not be read,
// and the repo each checkout was cloned from, both by its folder. A checkout with no origin ng can read is a repo of its own.
type CheckoutSnapshot struct {
	Files           CheckoutsFound
	Trackers        []TrackerFile
	TrackerProblems map[string]string
	Origins         map[string]Repo
}

// CheckCheckouts is ng check's checklist: a line for each service and each prefix, and a warning for each place it could not read.
func CheckCheckouts(found CheckoutSnapshot) []Check {
	checks := checkServiceCopies(found.Files)
	checks = append(checks, checkTrackerPrefixes(found)...)
	return append(checks, checkUnread(found.Files.Unread)...)
}

// checkUnread warns of each place ng check could not read in or as a .ng, and of the rest in one line, since a broad folder such as ~ holds many it may not read.
func checkUnread(unread []Unread) []Check {
	var checks []Check
	var elsewhere []Unread
	for _, u := range unread {
		if !UnderNg(u.Path) && path.Base(u.Path) != NgFolder {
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
	places, them := "a place", "it"
	if len(elsewhere) > 1 {
		places, them = strconv.Itoa(len(elsewhere))+" places", "them"
	}
	return append(checks, Check{Name: "outside every .ng", Group: unreadGroup, State: CheckBroken, Diagnostic: Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonCheckFailed,
		Summary:  "ng could not read " + places + " outside every .ng, so it checked nothing in " + them,
		Detail:   "the first is " + elsewhere[0].Where() + ": " + Printable(elsewhere[0].Why),
	}})
}

func checkServiceCopies(found CheckoutsFound) []Check {
	copies := serviceCopies(found.Checkouts)
	if len(copies) == 0 {
		return []Check{{Name: servicesGroup, State: CheckOK}}
	}
	var checks []Check
	for _, c := range copies {
		check := Check{Name: Printable(c.name), Group: servicesGroup, State: CheckOK}
		if c.differs() {
			check.State, check.Diagnostic = CheckBroken, c.diagnostic()
		} else if unread := unreadIn(c, found.Unread); len(unread) > 0 {
			check.State, check.Diagnostic = CheckBroken, Diagnostic{
				Severity: SeverityWarning,
				Reason:   ReasonCheckFailed,
				Summary:  "ng could not compare every file of " + Printable(c.name),
				Detail:   "it could not read " + InWords(unread),
			}
		}
		checks = append(checks, check)
	}
	return checks
}

func checkTrackerPrefixes(found CheckoutSnapshot) []Check {
	var checks []Check
	for _, dir := range slices.Sorted(maps.Keys(found.TrackerProblems)) {
		where := Printable(dir)
		checks = append(checks, Check{Name: where, Group: trackerFilesGroup, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "the tracker files in " + where + " cannot be read",
			Detail:   Printable(found.TrackerProblems[dir]),
		}})
	}
	index := IndexTrackers(oneCheckoutEach(found))
	prefixes := slices.AppendSeq(slices.Collect(maps.Keys(index.Winners)), maps.Keys(index.Clashes))
	slices.Sort(prefixes)
	for _, prefix := range prefixes {
		check := Check{Name: prefix, Group: trackersGroup, State: CheckOK}
		if clash, ok := index.Clashes[prefix]; ok {
			check.State, check.Diagnostic = CheckBroken, clash
		}
		checks = append(checks, check)
	}
	if len(prefixes)+len(found.TrackerProblems) == 0 {
		checks = append(checks, Check{Name: trackersGroup, State: CheckOK})
	}
	return checks
}

// unreadIn names each place ng check could not read that may hold a copy of c's service or a file of one: in a folder of it, the folder itself, or a .ng or its services folder above one.
func unreadIn(c serviceCopy, unread []Unread) []string {
	var hiding []string
	for _, u := range unread {
		_, name, _, inFolder := serviceFileOf(u.Path)
		_, folderName, _, isFolder := serviceFileOf(u.Path + "/" + ServiceSettingsName)
		above := path.Base(u.Path) == NgFolder || u.Path == repoServicesDir || strings.HasSuffix(u.Path, "/"+repoServicesDir)
		if inFolder && name == c.name || isFolder && folderName == c.name || above {
			hiding = append(hiding, u.Where())
		}
	}
	return hiding
}

// oneCheckoutEach keeps the tracker files of one checkout of each repo, the first by folder, since ng start reads one copy of a repo.
// So a second clone or a worktree never clashes with the first.
func oneCheckoutEach(found CheckoutSnapshot) []TrackerFile {
	type first struct {
		origin Repo
		dir    string
	}
	var firsts []first
	for _, dir := range slices.Sorted(maps.Keys(found.Origins)) {
		origin := found.Origins[dir]
		if !slices.ContainsFunc(firsts, func(f first) bool { return f.origin.Is(origin) }) {
			firsts = append(firsts, first{origin, dir})
		}
	}
	var kept []TrackerFile
	for _, file := range found.Trackers {
		origin, cloned := found.Origins[file.Repo.Name]
		if !cloned || slices.Contains(firsts, first{origin, file.Repo.Name}) {
			kept = append(kept, file)
		}
	}
	return kept
}
