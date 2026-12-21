package ng

// ShippedState is how a file ng ships compares to its copy on this Mac.
type ShippedState string

// The states a shipped file can be in. The zero value is ShippedMissing.
const (
	ShippedMissing ShippedState = ""
	ShippedCurrent ShippedState = "current"
	// ShippedOutdated means the file is one an older ng shipped, and the user never edited it.
	ShippedOutdated ShippedState = "outdated"
	// ShippedEdited means the user changed the file, so it is theirs and ng leaves it alone.
	ShippedEdited ShippedState = "edited"
)

// ShippedFile is one file ng ships for the user to edit, such as the worker's prompt or a tracker's script.
type ShippedFile struct {
	// Name is the file under the folder ng copies it to, written with slashes, such as worker/prompt.md under agents.
	Name  string
	Path  string
	State ShippedState
	// Problem says why ng cannot use the file, and is empty when it can.
	Problem string
	// Applied is what this run did to the file, and is empty when it did nothing.
	Applied SetupAction
}

// Action is what ng does to the file by itself: it writes a missing one and updates an outdated one.
// A file the user edited, or one ng cannot use, is left alone.
func (f ShippedFile) Action() (action SetupAction, needed bool) {
	switch {
	case f.Problem != "":
		return "", false
	case f.State == ShippedMissing:
		return WriteShippedFile, true
	case f.State == ShippedOutdated:
		return UpdateShippedFile, true
	}
	return "", false
}
