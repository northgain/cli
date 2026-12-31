package ng

import (
	"path/filepath"
	"slices"
	"strings"
)

// TrackerSeed is a tracker ng ships, and how each of its files stands on this Mac.
type TrackerSeed struct {
	// Name is the tracker's folder, the same in ng and on this Mac.
	Name string
	// Dir is the tracker's folder on this Mac.
	Dir   string
	Files []ShippedFile
}

// TrackerSeeds groups the files ng ships for its trackers, each named from the trackers folder, into one seed for each tracker's folder, in order.
// A file outside any tracker's folder belongs to no tracker, and one gone from ng and from this Mac to none.
func TrackerSeeds(files []ShippedFile) []TrackerSeed {
	var seeds []TrackerSeed
	for _, file := range files {
		name, _, inFolder := strings.Cut(file.Name, "/")
		if !inFolder || file.Gone() {
			continue
		}
		i := slices.IndexFunc(seeds, func(seed TrackerSeed) bool { return seed.Name == name })
		if i < 0 {
			trackers := strings.TrimSuffix(file.Path, filepath.FromSlash(file.Name))
			seeds = append(seeds, TrackerSeed{Name: name, Dir: filepath.Join(trackers, name)})
			i = len(seeds) - 1
		}
		seeds[i].Files = append(seeds[i].Files, file)
	}
	return seeds
}

// FindSeed finds the seed of the tracker named name among seeds, and reports false when ng ships no such tracker.
func FindSeed(seeds []TrackerSeed, name string) (TrackerSeed, bool) {
	i := slices.IndexFunc(seeds, func(seed TrackerSeed) bool { return seed.Name == name })
	if i < 0 {
		return TrackerSeed{}, false
	}
	return seeds[i], true
}

// SettingsWhere says where a settings file for the tracker goes: in a repo, from its root, and on this Mac.
func (s TrackerSeed) SettingsWhere() (inRepo, onMac string) {
	file := "<name>" + trackerExt
	return repoTrackersDir + "/" + s.Name + "/" + file, filepath.Join(s.Dir, file)
}

// SeedState is where a tracker seed stands on this Mac, in the words ng shows it in.
type SeedState string

// The states a seed can be in. Installing it again changes only one that is not installed or outdated.
const (
	SeedInstalled SeedState = "installed"
	// SeedEdited means the user changed a file of the seed, which makes it theirs, and it is still installed.
	SeedEdited       SeedState = "edited"
	SeedNotInstalled SeedState = "not installed"
	// SeedOutdated means installing would write a file: one an older ng wrote, or one that is missing beside the others.
	SeedOutdated SeedState = "outdated"
	// SeedBroken means ng cannot use a file of the seed, such as a folder in its place.
	SeedBroken SeedState = "broken"
)

// State is the state of the seed's files taken together, the one that most needs the user's attention.
func (s TrackerSeed) State() SeedState {
	missing, writes, edited := 0, 0, false
	for _, file := range s.Files {
		if file.Problem != "" {
			return SeedBroken
		}
		if _, needed := file.Action(); needed {
			writes++
		}
		if file.State == ShippedMissing {
			missing++
		}
		edited = edited || file.State == ShippedEdited
	}
	switch {
	case missing == len(s.Files):
		return SeedNotInstalled
	case writes > 0:
		return SeedOutdated
	case edited:
		return SeedEdited
	}
	return SeedInstalled
}

// Installed reports whether the seed is on this Mac as a whole, as ng ships it or as the user edited it.
func (s SeedState) Installed() bool {
	return s == SeedInstalled || s == SeedEdited
}
