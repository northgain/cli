package ng

// TrackerSeed is a tracker ng ships, and how each of its files stands on this Mac.
type TrackerSeed struct {
	// Name is the tracker's folder, the same in ng and on this Mac.
	Name  string
	Files []ShippedFile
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
